package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestListenBrainz287Privacy preserves private isolation while ISSUE-321 aligns public reads with upstream.
func TestListenBrainz287Privacy(t *testing.T) {
	a := newProfileTestApp(t)
	ctx := context.Background()
	read := "first-key"
	other := "second-key"

	ts := time.Now().Add(-time.Hour).Unix()
	for i, key := range []string{"first-key", "second-key"} {
		for j := 0; j <= i; j++ {
			w := a.request("POST", "/apis/listenbrainz/1/submit-listens", listenBody("single", fmt.Sprintf("Track %d", i), ts+int64(j*300)), key, false)
			require.Equal(t, 200, w.Code, w.Body.String())
		}
	}
	resolveFixtureHistory(t, a)
	p, err := a.store.GetListeningProfileByID(ctx, 1)
	require.NoError(t, err)
	// History now follows the same public/private contract (ISSUE-338).
	paths := []string{"/user/%s/listens", "/user/%s/listen-count", "/stats/user/%s/artists", "/stats/user/%s/recordings"}
	for _, private := range []bool{false, true} {
		require.NoError(t, a.store.UpdateListeningProfile(ctx, p.ID, p.DisplayName, nil, &private))
		for _, path := range paths {
			own := fmt.Sprintf("/apis/listenbrainz/1"+path, p.Slug)
			for _, tc := range []struct {
				key  string
				want int
			}{{"", 200}, {read, 200}, {"phone-key", 200}, {other, 404}, {"invalid", 404}, {"unknown-key", 404}} {
				want := tc.want
				if !private {
					want = 200
				} else if tc.key == "" {
					want = 404
				}
				for _, cookie := range []bool{false, true} {
					w := a.request("GET", own, "", tc.key, cookie)
					require.Equal(t, want, w.Code, w.Body.String())
					require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
					if want == 200 && tc.key == read && path == "/stats/user/%s/recordings" {
						require.Contains(t, w.Body.String(), "Track 0")
						require.NotContains(t, w.Body.String(), "Track 1")
					}
				}
			}
			missing := a.request("GET", fmt.Sprintf("/apis/listenbrainz/1"+path, "missing"), "", "invalid", true)
			denied := a.request("GET", own, "", "invalid", true)
			if private {
				require.Equal(t, 404, denied.Code)
			}
			require.Equal(t, 404, missing.Code)
		}
	}
	// Public reads ignore credentials; private reads never acquire browser-session authority.
	for _, headers := range []map[string]string{{"Authorization": ""}, {"Authorization": "Bearer first-key"}, {"Authorization": "Token first-key, Token second-key"}} {
		w := taskRequest139(a, "GET", "/apis/listenbrainz/1/user/second/listen-count", a.cookie, nil, headers)
		require.Equal(t, 200, w.Code)
	}
	require.Equal(t, 400, a.request("GET", "/apis/listenbrainz/1/validate-token", "", "", true).Code)
	for _, header := range []string{"", "Token ", "Bearer bad"} {
		w := taskRequest139(a, "GET", "/apis/listenbrainz/1/validate-token", a.cookie, nil, map[string]string{"Authorization": header})
		require.Equal(t, 400, w.Code)
	}
	w := a.request("GET", "/apis/listenbrainz/1/user/second/listen-count", "", other, false)
	require.Equal(t, 200, w.Code)
	require.JSONEq(t, `{"payload":{"count":2}}`, w.Body.String())
	// The same existing key keeps submitting; revocation immediately removes both authorities.
	require.Equal(t, 200, a.request("POST", "/apis/listenbrainz/1/submit-listens", listenBody("single", "Allowed", ts+100), read, true).Code)
	for _, key := range []string{read, "first-key", other} {
		w := a.request("GET", "/apis/listenbrainz/1/validate-token", "", key, false)
		require.Equal(t, 200, w.Code)
		require.Contains(t, w.Body.String(), `"valid":true`)
	}
	require.NoError(t, a.store.Exec(`DELETE FROM api_keys WHERE key=?`, read))
	w = a.request("GET", "/apis/listenbrainz/1/validate-token", "", read, true)
	require.Equal(t, 200, w.Code)
	require.JSONEq(t, `{"code":200,"message":"Token invalid.","valid":false}`, w.Body.String())
	require.Equal(t, 404, a.request("GET", "/apis/listenbrainz/1/user/"+p.Slug+"/listen-count", "", read, true).Code)
	for _, path := range []string{"stats/user/second/releases", "stats/user/second/listening-activity", "delete-listen", "feedback/recording-feedback", "recommendations"} {
		for _, method := range []string{"GET", "POST"} {
			require.Equal(t, 404, a.request(method, "/apis/listenbrainz/1/"+path, `{}`, other, true).Code, path)
		}
	}
}

// TestListenBrainz287Pagination checks non-page-aligned offsets, totals beyond the last item and limits.
func TestListenBrainz287Pagination(t *testing.T) {
	a := taskApp139(t)
	require.NoError(t, a.store.Exec(`INSERT INTO listens(profile_id,track_id,listened_at) VALUES(2,13,1700000000)`))
	for _, entity := range []string{"artists", "recordings"} {
		base := "/apis/listenbrainz/1/stats/user/second/" + entity
		for _, query := range []string{"count=-1", "range=garbage", "count=", "offset="} {
			require.Equal(t, 400, a.request("GET", base+"?"+query, "", "", false).Code, query)
		}
		for _, query := range []string{"count=0", "offset=10000", "offset=10001", "offset=99999999999999999999999", "count=1001", "count=1&count=2", "count=2&offset=1"} {
			w := a.request("GET", base+"?"+query, "", "", false)
			require.Equal(t, 200, w.Code, w.Body.String())
			var body struct {
				Payload map[string]any `json:"payload"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			totalKey := "total_artist_count"
			want := float64(1)
			if entity == "recordings" {
				totalKey = "total_recording_count"
				want = 1 // The other fixture event is undated and outside ListenBrainz statistics.
			}
			require.Equal(t, want, body.Payload[totalKey])
			require.IsType(t, []any{}, body.Payload[entity])
		}
	}
}

// TestListenBrainz287KeyUI uses the unchanged form and verifies the shared-key warning.
func TestListenBrainz287KeyUI(t *testing.T) {
	a := taskApp139(t)
	page := taskRequest139(a, "GET", "/admin?profile=2&section=keys", a.cookie, nil, nil)
	require.Equal(t, 200, page.Code, page.Body.String())
	require.Contains(t, page.Body.String(), "Keep it safe like a password.")
	form := url.Values{"csrf_token": {taskField139(t, page, "csrf_token")}, "submission_token": {taskField139(t, page, "submission_token")}, "profile_slug": {"second"}, "label": {"NaviBeat"}}
	w := taskRequest139(a, "POST", "/admin/profile/2/keys/create", a.cookie, form, nil)
	require.Equal(t, 303, w.Code, w.Body.String())
	keys, err := a.store.GetApiKeysByProfileID(context.Background(), 2)
	require.NoError(t, err)
	key := keys[len(keys)-1]
	private := true
	p, err := a.store.GetListeningProfileByID(context.Background(), 2)
	require.NoError(t, err)
	require.NoError(t, a.store.UpdateListeningProfile(context.Background(), 2, p.DisplayName, nil, &private))
	require.Equal(t, 200, a.request("GET", "/apis/listenbrainz/1/user/second/listen-count", "", key.Key, false).Code)
	require.Equal(t, 200, a.request("POST", "/apis/listenbrainz/1/submit-listens", listenBody("single", "New key", time.Now().Add(-time.Hour).Unix()), key.Key, false).Code)
	pt := taskRequest139(a, "GET", "/admin?profile=2&section=keys", a.cookie, nil, map[string]string{"Cookie": "tunetrail_session=" + a.cookie + "; tunetrail_language=pt-BR"})
	require.Equal(t, 200, pt.Code)
	require.Contains(t, pt.Body.String(), "Guarde-a como uma senha.")
	require.NotContains(t, pt.Body.String(), "read-stats")
	require.Len(t, key.Key, 48)
	require.NotContains(t, key.Key, ".")
	require.Contains(t, a.request("GET", "/apis/listenbrainz/1/validate-token", "", key.Key, false).Body.String(), `"user_name":"second"`)
}
