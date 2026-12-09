package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// MaxStreamedJSONBytes bounds one Spotify, Last.fm or Maloja file. These formats
// stream one item at a time (ISSUE-298), so the bound only caps the work done on a
// single file; it matches the upload limit so no accepted upload is refused here.
const MaxStreamedJSONBytes int64 = MaxUploadBytes

// jsonStream reads one JSON document token by token with memory proportional to a
// single item (ISSUE-298). Every token and item is read under the per-value budget
// that streamKoitoJSON uses, and items pass the same depth and string checks.
type jsonStream struct {
	ctx    context.Context
	budget *io.LimitedReader
	dec    *json.Decoder
}

// newJSONStream starts at the beginning of the file through its own section reader,
// so it does not depend on (or move) the file offset used by the hashing pass.
func newJSONStream(ctx context.Context, file *os.File) (*jsonStream, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > MaxStreamedJSONBytes {
		return nil, invalidFile(fmt.Errorf("JSON exceeds import limit"))
	}
	budget := &io.LimitedReader{R: &contextReader{ctx: ctx, reader: io.NewSectionReader(file, 0, info.Size())}}
	return &jsonStream{ctx: ctx, budget: budget, dec: json.NewDecoder(budget)}, nil
}

// fileSizeUnchanged refuses a file whose size differs from the one validated in the
// first pass, so a file still being copied into the import folder is never admitted
// from a different content than the one that was checked (ISSUE-298).
func fileSizeUnchanged(file *os.File, validated int64) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size() != validated {
		return invalidFile(fmt.Errorf("file changed during import"))
	}
	return nil
}

// token returns the next token, refilling the per-value budget first.
func (s *jsonStream) token() (json.Token, error) {
	s.budget.N = maxStreamValueBytes + 1
	token, err := s.dec.Token()
	if err != nil {
		return nil, streamValueError(s.ctx, s.budget, err)
	}
	return token, nil
}

// delim consumes a token and requires it to be the given delimiter.
func (s *jsonStream) delim(want json.Delim, what string) error {
	token, err := s.token()
	if err != nil {
		return err
	}
	if got, ok := token.(json.Delim); !ok || got != want {
		return invalidFile(fmt.Errorf("%s", what))
	}
	return nil
}

// elements walks a JSON array, calling each once per element; each must consume
// exactly that element from the stream. A null stands for an empty array, as it did
// when the whole file was decoded into a slice.
func (s *jsonStream) elements(what string, each func() error) error {
	token, err := s.token()
	if err != nil {
		return err
	}
	if token == nil {
		return nil
	}
	if got, ok := token.(json.Delim); !ok || got != '[' {
		return invalidFile(fmt.Errorf("%s must be a JSON array", what))
	}
	for s.dec.More() {
		if err = s.ctx.Err(); err != nil {
			return err
		}
		if err = each(); err != nil {
			return err
		}
	}
	return s.delim(']', what+" array is not terminated")
}

// fields walks a JSON object, calling field with each key; field must consume the
// value. A key is matched case-insensitively and at most once, like the decoder did.
func (s *jsonStream) fields(what string, field func(key string) error) error {
	if err := s.delim('{', what+" must be a JSON object"); err != nil {
		return err
	}
	for s.dec.More() {
		token, err := s.token()
		if err != nil {
			return err
		}
		key, ok := token.(string)
		if !ok {
			return invalidFile(fmt.Errorf("field name must be a string"))
		}
		if len(key) > maxStreamStringBytes {
			return invalidFile(fmt.Errorf("field name exceeds size limit"))
		}
		if err = field(key); err != nil {
			return err
		}
	}
	return s.delim('}', what+" object is not terminated")
}

// matches reports whether a field name selects the wanted field, ignoring case.
func matches(key, want string) bool { return strings.EqualFold(key, want) }

// rawValue reads one item under the per-value size, depth and string limits.
func (s *jsonStream) rawValue() (json.RawMessage, error) {
	s.budget.N = maxStreamValueBytes + 1
	var raw json.RawMessage
	if err := s.dec.Decode(&raw); err != nil {
		if s.budget.N == 0 {
			return nil, invalidFile(fmt.Errorf("file item exceeds size limit"))
		}
		return nil, streamValueError(s.ctx, s.budget, err)
	}
	if len(raw) > maxStreamValueBytes {
		return nil, invalidFile(fmt.Errorf("file item exceeds size limit"))
	}
	if err := checkStreamValue(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// skipValue discards one value of a field the importer does not use, still
// enforcing the depth and string limits and reading no more than a token at a time.
func (s *jsonStream) skipValue() error {
	depth := 0
	for {
		token, err := s.token()
		if err != nil {
			return err
		}
		switch value := token.(type) {
		case json.Delim:
			if value == '{' || value == '[' {
				depth++
				if depth > maxStreamDepth {
					return invalidFile(fmt.Errorf("JSON exceeds depth limit"))
				}
			} else {
				depth--
			}
		case string:
			if len(value) > maxStreamStringBytes {
				return invalidFile(fmt.Errorf("JSON string exceeds size limit"))
			}
		}
		if depth == 0 {
			return nil
		}
	}
}

// item decodes one array element into target with the same semantics as the former
// whole-file decode: unknown fields are ignored and a malformed value refuses the file.
func (s *jsonStream) item(target any) error {
	raw, err := s.rawValue()
	if err != nil {
		return err
	}
	if err = json.Unmarshal(raw, target); err != nil {
		return invalidFile(err)
	}
	return nil
}

// end requires the document to finish here, with nothing but whitespace after it.
func (s *jsonStream) end() error {
	s.budget.N = maxStreamValueBytes + 1
	_, err := s.dec.Token()
	if errors.Is(err, io.EOF) {
		return s.ctx.Err()
	}
	if err == nil {
		return invalidFile(fmt.Errorf("extra JSON document"))
	}
	return streamValueError(s.ctx, s.budget, err)
}

// countItem enforces the item limit before an element is read.
func countItem(count *int) error {
	*count++
	if *count > MaxImportItems {
		return invalidFile(fmt.Errorf("too many import items"))
	}
	return nil
}

// streamSpotifyJSON streams a Spotify extended history (a JSON array of plays) one
// item at a time (ISSUE-298).
func streamSpotifyJSON(ctx context.Context, file *os.File, consume func(*SpotifyExportItem) error) error {
	s, err := newJSONStream(ctx, file)
	if err != nil {
		return err
	}
	count := 0
	err = s.elements("Spotify export", func() error {
		if err := countItem(&count); err != nil {
			return err
		}
		var item SpotifyExportItem
		if err := s.item(&item); err != nil {
			return err
		}
		return consume(&item)
	})
	if err != nil {
		return err
	}
	return s.end()
}

// streamLastFMJSON streams a Last.fm export (a JSON array of pages, each with a
// "track" array) one track at a time. Pages and tracks both count toward the item limit.
func streamLastFMJSON(ctx context.Context, file *os.File, consume func(*LastFMTrack) error) error {
	s, err := newJSONStream(ctx, file)
	if err != nil {
		return err
	}
	pages, tracks := 0, 0
	err = s.elements("Last.fm export", func() error {
		if err := countItem(&pages); err != nil {
			return err
		}
		seenTrack := false
		return s.fields("Last.fm page", func(key string) error {
			if !matches(key, "track") {
				return s.skipValue()
			}
			if seenTrack {
				return invalidFile(fmt.Errorf("duplicate track field in a Last.fm page"))
			}
			seenTrack = true
			return s.elements("track", func() error {
				if err := countItem(&tracks); err != nil {
					return err
				}
				var track LastFMTrack
				if err := s.item(&track); err != nil {
					return err
				}
				return consume(&track)
			})
		})
	})
	if err != nil {
		return err
	}
	return s.end()
}

// streamMalojaJSON streams a Maloja export (an object with a "scrobbles" array) one
// scrobble at a time; any other field is skipped without being buffered.
func streamMalojaJSON(ctx context.Context, file *os.File, consume func(*MalojaExportItem) error) error {
	s, err := newJSONStream(ctx, file)
	if err != nil {
		return err
	}
	count := 0
	seenScrobbles := false
	err = s.fields("Maloja export", func(key string) error {
		if !matches(key, "scrobbles") {
			return s.skipValue()
		}
		if seenScrobbles {
			return invalidFile(fmt.Errorf("duplicate scrobbles field"))
		}
		seenScrobbles = true
		return s.elements("scrobbles", func() error {
			if err := countItem(&count); err != nil {
				return err
			}
			var item MalojaExportItem
			if err := s.item(&item); err != nil {
				return err
			}
			return consume(&item)
		})
	})
	if err != nil {
		return err
	}
	return s.end()
}
