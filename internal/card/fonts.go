package card

import (
	"fmt"
	"io"
	"os"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
)

// maxFontBytes bounds each font read. The CJK fallback is larger than the 4 MiB limit
// of internal/webassets, so card fonts are loaded here and never served over HTTP.
const maxFontBytes = 24 << 20

// Font file names inside the "fonts" directory of the web assets.
const (
	fontHead400 = "LeagueSpartan-Regular.ttf"
	fontHead500 = "LeagueSpartan-Medium.ttf"
	fontHead600 = "LeagueSpartan-SemiBold.ttf"
	fontBody    = "Jost-Regular.ttf"
	// fontFallback covers Japanese, Chinese and Korean (and Cyrillic and Greek).
	fontFallback = "NotoSansCJKjp-Regular.otf"
)

// Fonts parses each file once, on first use. The parsed fonts are safe for concurrent
// use; faces are not, so each rendering creates and closes its own.
type Fonts struct {
	dir    string
	mu     sync.Mutex
	parsed map[string]*sfnt.Font
}

// NewFonts reads fonts lazily from dir; nothing is loaded until the first card.
func NewFonts(dir string) *Fonts { return &Fonts{dir: dir, parsed: map[string]*sfnt.Font{}} }

func (f *Fonts) load(name string) (*sfnt.Font, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if parsed := f.parsed[name]; parsed != nil {
		return parsed, nil
	}
	// os.Root keeps the read inside the assets directory, symlinks included.
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		return nil, fmt.Errorf("card fonts: %w", err)
	}
	defer root.Close()
	file, err := root.Open(name)
	if err != nil {
		return nil, fmt.Errorf("card fonts: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxFontBytes+1))
	if err != nil {
		return nil, fmt.Errorf("card font %s: %w", name, err)
	}
	if len(data) > maxFontBytes {
		return nil, fmt.Errorf("card font %s exceeds the size limit", name)
	}
	parsed, err := opentype.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("card font %s: %w", name, err)
	}
	f.parsed[name] = parsed
	return parsed, nil
}

type faceKey struct {
	name string
	size float64
}

type face struct {
	font *sfnt.Font
	face font.Face
}

// faces is the per-rendering face cache.
type faces struct {
	fonts *Fonts
	open  map[faceKey]face
	buf   sfnt.Buffer
	err   error // first load failure; the rendering is discarded when set
}

func (s *faces) get(name string, size float64) (face, bool) {
	key := faceKey{name, size}
	if v, ok := s.open[key]; ok {
		return v, true
	}
	parsed, err := s.fonts.load(name)
	if err == nil {
		var v font.Face
		v, err = opentype.NewFace(parsed, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		if err == nil {
			s.open[key] = face{parsed, v}
			return s.open[key], true
		}
	}
	if s.err == nil {
		s.err = err
	}
	return face{}, false
}

// pick chooses per character: the requested font, or the fallback when it lacks the glyph.
func (s *faces) pick(name string, size float64, r rune) (face, bool) {
	primary, ok := s.get(name, size)
	if !ok {
		return primary, false
	}
	if index, err := primary.font.GlyphIndex(&s.buf, r); err == nil && index != 0 {
		return primary, true
	}
	fallback, ok := s.get(fontFallback, size)
	if !ok {
		return primary, false
	}
	if index, err := fallback.font.GlyphIndex(&s.buf, r); err == nil && index != 0 {
		return fallback, true
	}
	// Neither font has it (Arabic, emoji): the primary draws its neutral missing glyph.
	return primary, true
}

func (s *faces) close() {
	for _, v := range s.open {
		_ = v.face.Close()
	}
}
