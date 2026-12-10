package reconciliation

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fixtureZIP contains only synthetic music and account metadata, never a real export.
func fixtureZIP(t *testing.T, n int) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, err := z.Create("listens/2024/01.jsonl")
	require.NoError(t, err)
	for i := range n {
		_, err = fmt.Fprintf(f, "{\"listened_at\":%d,\"track_metadata\":{\"artist_name\":\"Fictional artist\",\"track_name\":\"Fictional song %d\",\"additional_info\":{\"music_service\":\"spotify.com\",\"submission_client\":\"listenbrainz\",\"spotify_id\":\"synthetic-track\"}}}\n", 1700000000+i, i)
		require.NoError(t, err)
	}
	f, err = z.Create("user.json")
	require.NoError(t, err)
	_, err = f.Write([]byte(`{"name":"ignored-fictional-account"}`))
	require.NoError(t, err)
	require.NoError(t, z.Close())
	return b.Bytes()
}

// TestExportClient087 exercises request/list/recovery/download exclusively through httptest.
func TestExportClient087(t *testing.T) {
	archive := fixtureZIP(t, 1646)
	created := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Empty(t, r.URL.RawQuery)
		require.Equal(t, "Token synthetic-only", r.Header.Get("Authorization"))
		require.Contains(t, r.UserAgent(), "TuneTrail/")
		switch r.URL.Path {
		case "/1/validate-token":
			fmt.Fprint(w, `{"valid":true,"user_name":"fictional"}`)
		case "/1/export/list":
			fmt.Fprint(w, `[]`)
		case "/1/export/":
			require.Equal(t, "POST", r.Method)
			created++
			fmt.Fprint(w, `{"export_id":42,"status":"waiting"}`)
		case "/1/export/42":
			fmt.Fprint(w, `{"export_id":42,"status":"completed"}`)
		case "/1/export/42/download":
			w.Header().Set("Content-Type", "application/zip")
			_, err := w.Write(archive)
			require.NoError(t, err)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c := Client{Base: server.URL + "/1"}
	ctx := t.Context()
	name, err := c.Account(ctx, "synthetic-only")
	require.NoError(t, err)
	require.Equal(t, "fictional", name)
	e, err := c.Begin(ctx, "synthetic-only", time.Now())
	require.NoError(t, err)
	require.EqualValues(t, 42, e.ID)
	e, err = c.Status(ctx, "synthetic-only", 42)
	require.NoError(t, err)
	require.Equal(t, "completed", e.Status)
	items, err := c.Download(ctx, "synthetic-only", 42, t.TempDir())
	require.NoError(t, err)
	require.Len(t, items, 1646)
	require.Equal(t, "listenbrainz", items[0].Snapshot.Client)
	require.Equal(t, "spotify.com", items[0].Snapshot.MusicService)
	require.Equal(t, 1, created)
	raw, err := json.Marshal(items)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "ignored-fictional-account")
}

// TestExportClientRefusals087 proves errors and redirects cannot leak a credential to another origin.
func TestExportClientRefusals087(t *testing.T) {
	leaked := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked = true }))
	defer target.Close()
	for _, body := range []string{`{"valid":false}`, `null`, `{broken`} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
			defer server.Close()
			_, err := (Client{Base: server.URL}).Account(t.Context(), "synthetic-secret")
			require.ErrorIs(t, err, ErrRemote)
			require.NotContains(t, err.Error(), "synthetic-secret")
		})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 302) }))
	defer server.Close()
	_, err := (Client{Base: server.URL}).Account(context.Background(), "synthetic-secret")
	require.ErrorIs(t, err, ErrRemote)
	require.False(t, leaked)
	_, err = ReadArchive(t.Context(), bytes.NewReader([]byte("bad zip")), 7)
	require.Error(t, err)
}

// TestPendingExportIsReused087 prevents a new export from being created for every status update.
func TestPendingExportIsReused087(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/export/list", r.URL.Path)
		fmt.Fprint(w, `[{"export_id":99,"status":"in_progress"}]`)
	}))
	defer server.Close()
	e, err := (Client{Base: server.URL}).Begin(t.Context(), "synthetic", time.Now())
	require.NoError(t, err)
	require.EqualValues(t, 99, e.ID)
	// A malformed member refuses the whole preview instead of silently omitting listens.
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, err := z.Create("listens/x.jsonl")
	require.NoError(t, err)
	_, err = fmt.Fprint(f, strings.Repeat("x", 1<<20+1))
	require.NoError(t, err)
	require.NoError(t, z.Close())
	_, err = ReadArchive(t.Context(), bytes.NewReader(b.Bytes()), int64(b.Len()))
	require.Error(t, err)
}
