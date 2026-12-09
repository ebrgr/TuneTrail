package engine

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ebrgr/TuneTrail/internal/cfg"
	"github.com/ebrgr/TuneTrail/internal/importer"
	"github.com/ebrgr/TuneTrail/internal/mbz"
	"github.com/stretchr/testify/require"
)

// TestImportErrorContract297 covers the zero-productive file rule: a Spotify file in
// the wrong format fails with reasons, an empty file and a fully duplicated replay
// stay successful (ISSUE-297).
func TestImportErrorContract297(t *testing.T) {
	a := newProfileTestApp(t)
	ctx := context.Background()
	mb := &mbz.MbzErrorCaller{}
	write := func(name, content string) string {
		f := filepath.Join(t.TempDir(), name)
		require.NoError(t, os.WriteFile(f, []byte(content), 0600))
		return f
	}

	t.Run("spotify wrong format fails with reasons", func(t *testing.T) {
		// The non-extended export has endTime/artistName keys and no reason_end.
		f := write("wrong", `[{"endTime":"2023-11-14 22:13","artistName":"Fictional Artist","trackName":"Fictional Track","msPlayed":1000},{"endTime":"2023-11-14 22:14","artistName":"Fictional Artist","trackName":"Fictional Track 2","msPlayed":1000}]`)
		result, err := importer.Upload(ctx, a.store, mb, 2, "spotify", f)
		require.ErrorIs(t, err, importer.ErrNothingAdmitted)
		require.ErrorIs(t, err, importer.ErrInvalidFile)
		require.Equal(t, 2, result.Processed)
		require.Equal(t, 2, result.Ignored)
		require.Equal(t, 2, result.NotTrackDone)
		require.Zero(t, result.Pending+result.Imported+result.Duplicates)
		require.Contains(t, err.Error(), "not_trackdone=2")
	})

	t.Run("empty files are not failures", func(t *testing.T) {
		for format, content := range map[string]string{"spotify": `[]`, "lastfm": `[]`, "maloja": `{"scrobbles":[]}`} {
			result, err := importer.Upload(ctx, a.store, mb, 2, format, write(format, content))
			require.NoError(t, err, format)
			require.Zero(t, result.Processed, format)
		}
	})

	t.Run("zero-byte file is an invalid file, not a success", func(t *testing.T) {
		result, err := importer.Upload(ctx, a.store, mb, 2, "spotify", write("zero", ""))
		require.ErrorIs(t, err, importer.ErrInvalidFile)
		require.Equal(t, 1, result.InvalidJSON)
	})

	t.Run("fully duplicated replay is a success", func(t *testing.T) {
		f := write("replay", `[{"ts":"2023-11-14T22:13:20Z","master_metadata_track_name":"Fictional Track R","master_metadata_album_artist_name":"Fictional Artist R","master_metadata_album_album_name":"Fictional Album R","reason_end":"trackdone","ms_played":100000}]`)
		first, err := importer.Upload(ctx, a.store, mb, 2, "spotify", f)
		require.NoError(t, err)
		require.Equal(t, 1, first.Pending, "%+v", first)
		// A replay of a still-pending receipt is pending; resolve it first, as a worker would.
		resolveFixtureHistory(t, a)
		second, err := importer.Upload(ctx, a.store, mb, 2, "spotify", f)
		require.NoError(t, err)
		require.Equal(t, 1, second.Duplicates)
		require.Zero(t, second.Pending)
	})

	t.Run("reasons are counted per importer", func(t *testing.T) {
		result, err := importer.Upload(ctx, a.store, mb, 2, "lastfm", write("lfm", `[{"track":[{"artist":{"#text":""},"name":"T","date":{"uts":"1700000000"}},{"artist":{"#text":"A"},"name":"","date":{"uts":"1700000000"}},{"artist":{"#text":"A"},"name":"T","date":{"uts":"x","#text":"nope"}},{"artist":{"#text":"A"},"name":"Fictional Track L","date":{"uts":"1700000000"}}]}]`))
		require.NoError(t, err)
		require.Equal(t, 1, result.MissingArtist)
		require.Equal(t, 1, result.MissingTitle)
		require.Equal(t, 1, result.BadDate)
		require.Equal(t, 3, result.Ignored)
		require.Equal(t, 1, result.Pending)
		require.Equal(t, "missing_artist=1, missing_title=1, bad_date=1", result.ReasonSummary())
	})

	t.Run("manual folder reports the reason and quarantines the file", func(t *testing.T) {
		dir := filepath.Join(cfg.ConfigDir(), "import", "1")
		require.NoError(t, os.MkdirAll(dir, 0700))
		name := "Streaming_History_Audio_297.json"
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(`[{"endTime":"2023-11-14 22:13","artistName":"A","trackName":"T"}]`), 0600))
		w := a.request("POST", "/apis/web/v1/profiles/default/import", `{"filename":"`+name+`"}`, "", true)
		require.Equal(t, 400, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "not_trackdone=1")
		require.NotContains(t, w.Body.String(), "some records may have been saved")
		failed, err := filepath.Glob(filepath.Join(cfg.ConfigDir(), "import_failed", "1", "*"+name))
		require.NoError(t, err)
		require.Len(t, failed, 1)
	})

	t.Run("admin upload reports the reason when nothing was admitted", func(t *testing.T) {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		require.NoError(t, writer.WriteField("format", "spotify"))
		part, err := writer.CreateFormFile("file", "wrong.json")
		require.NoError(t, err)
		_, err = part.Write([]byte(`[{"endTime":"2023-11-14 22:13","artistName":"A","trackName":"T"}]`))
		require.NoError(t, err)
		require.NoError(t, writer.Close())
		r := httptest.NewRequest("POST", "http://koito.test/apis/web/v1/profiles/default/import", bytes.NewReader(body.Bytes()))
		r.Header.Set("Content-Type", writer.FormDataContentType())
		r.AddCookie(&http.Cookie{Name: "tunetrail_session", Value: a.cookie})
		w := httptest.NewRecorder()
		a.router.ServeHTTP(w, r)
		require.Equal(t, 400, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "not_trackdone=1")
		require.NotContains(t, w.Body.String(), "some records may have been saved")
	})
}
