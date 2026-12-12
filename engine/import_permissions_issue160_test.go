package engine

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// TestOwnerHTTPImportProvenance160 covers HTML upload, replay and the later anonymous lazy image fetch.
func TestOwnerHTTPImportProvenance160(t *testing.T) {
	for _, mode := range []string{"html-upload"} {
		t.Run(mode, func(t *testing.T) {
			a := newProfileTestApp(t)
			cookie, p := owner160(t, a)
			var hits atomic.Int32
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); _, _ = w.Write([]byte("internal service")) }))
			defer target.Close()
			artistMBID, albumMBID, trackMBID := uuid.NewString(), uuid.NewString(), uuid.NewString()
			data := fmt.Sprintf(`{"version":"1","listens":[{"listened_at":"2023-11-14T22:13:20Z","track":{"mbid":%q,"aliases":[{"alias":"HTTP Track","is_primary":true}]},"album":{"mbid":%q,"aliases":[{"alias":"HTTP Album","is_primary":true}],"image_url":%q},"artists":[{"mbid":%q,"aliases":[{"alias":"HTTP Artist","is_primary":true}]}]}]}`, trackMBID, albumMBID, target.URL, artistMBID)
			switch mode {
			case "html-upload":
				page := taskRequest139(a, "GET", "/account/history", cookie, nil, nil)
				require.Equal(t, 200, page.Code)
				fields := map[string]string{"format": "koito", "confirm": "1", "profile_name": p.DisplayName, "profile_slug": p.Slug, "csrf_token": taskField139(t, page, "csrf_token"), "submission_token": taskField139(t, page, "submission_token")}
				// Browser multipart forms put CSRF first; keep the existing parser contract intact.
				var body bytes.Buffer
				writer := multipart.NewWriter(&body)
				require.NoError(t, writer.WriteField("csrf_token", fields["csrf_token"]))
				delete(fields, "csrf_token")
				for key, value := range fields {
					require.NoError(t, writer.WriteField(key, value))
				}
				part, err := writer.CreateFormFile("file", "history.json")
				require.NoError(t, err)
				_, err = part.Write([]byte(data))
				require.NoError(t, err)
				require.NoError(t, writer.Close())
				request := httptest.NewRequest("POST", fmt.Sprintf("http://koito.test/admin/profile/%d/import", p.ID), &body)
				request.Header.Set("Content-Type", writer.FormDataContentType())
				request.AddCookie(&http.Cookie{Name: "tunetrail_session", Value: cookie})
				response := httptest.NewRecorder()
				a.router.ServeHTTP(response, request)
				require.Equal(t, 303, response.Code, response.Body.String())
				followed := taskRequest139(a, "GET", response.Header().Get("Location"), cookie, nil, nil)
				require.Equal(t, 200, followed.Code, followed.Body.String())
				require.Contains(t, followed.Body.String(), "Pending: 1")
			}
			// Replaying the owner's HTML upload must reuse its receipt and declared identities.
			actor := &profileTestApp{store: a.store, router: a.router, cookie: cookie}
			duplicate := actor.adminUpload(t, "POST", fmt.Sprintf("/admin/profile/%d/import", p.ID), map[string]string{"format": "koito"}, "file", "history.json", []byte(data), true)
			require.Equal(t, 303, duplicate.Code, duplicate.Body.String())
			resolveFixtureHistory(t, a)
			for _, table := range []string{"artists", "releases", "tracks", "listens"} {
				var count int
				require.NoError(t, a.store.QueryRow(`SELECT COUNT(*) FROM `+table).Scan(&count))
				require.Equal(t, 1, count, table)
			}
			var source, imageID string
			require.NoError(t, a.store.QueryRow(`SELECT image_source,image FROM releases WHERE image IS NOT NULL LIMIT 1`).Scan(&source, &imageID))
			require.Equal(t, target.URL+"#tunetrail-public-only", source)
			for _, table := range []string{"artists", "releases", "tracks"} {
				var count int
				require.NoError(t, a.store.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE musicbrainz_id IS NOT NULL`).Scan(&count))
				require.Equal(t, 1, count)
			}
			var provenance string
			require.NoError(t, a.store.QueryRow(`SELECT source FROM artist_aliases WHERE alias='HTTP Artist'`).Scan(&provenance))
			require.Equal(t, fmt.Sprintf("ProfileImport:%d", p.ID), provenance)
			response := json160(a, "GET", "/image/"+imageID+"/128x128.webp", "", "", "")
			require.Equal(t, 200, response.Code, response.Body.String())
			require.True(t, strings.HasPrefix(response.Header().Get("Content-Type"), "image/svg+xml"))
			require.Zero(t, hits.Load(), "lazy image download reached an internal service")
		})
	}
}
