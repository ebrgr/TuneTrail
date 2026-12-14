package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestPlayerKeysSelectOwnHistoryBeforeSessionCookies verifies scope, credential precedence and the unchanged anonymous path.
func TestPlayerKeysSelectOwnHistoryBeforeSessionCookies(t *testing.T) {
	for _, multiple := range []bool{false, true} {
		for _, private := range []bool{false, true} {
			t.Run(fmt.Sprintf("multiple=%t/private=%t", multiple, private), func(t *testing.T) {
				a := newProfileTestApp(t)
				if !multiple {
					require.NoError(t, a.store.Exec("DELETE FROM listening_profiles WHERE id<>1"))
				}
				if private {
					require.NoError(t, a.store.Exec("UPDATE listening_profiles SET require_login=1"))
				}
				ts := time.Now().Add(-time.Hour).Unix()
				require.Equal(t, 200, a.request("POST", "/apis/listenbrainz/1/submit-listens", listenBody("single", "Fictional Alpha", ts), "first-key", false).Code)
				if multiple {
					require.Equal(t, 200, a.request("POST", "/apis/listenbrainz/1/submit-listens", listenBody("single", "Fictional Beta", ts), "second-key", false).Code)
					require.Equal(t, 200, a.request("POST", "/apis/listenbrainz/1/submit-listens", listenBody("single", "Fictional Gamma", ts+60), "second-key", false).Code)
				}
				resolveFixtureHistory(t, a)
				for _, endpoint := range []string{"stats", "listens"} {
					path := "/apis/tunetrail/v1/" + endpoint
					for _, cookie := range []bool{false, true} {
						w := a.request("GET", path, "", "first-key", cookie)
						require.Equal(t, 200, w.Code, w.Body.String())
						require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
						require.Contains(t, w.Header().Values("Vary"), "Authorization")
						var body map[string]any
						require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
						if endpoint == "stats" {
							require.Equal(t, float64(1), body["listen_count"])
						} else {
							require.Contains(t, w.Body.String(), "Fictional Alpha")
							require.NotContains(t, w.Body.String(), "Fictional Beta")
						}
						require.Equal(t, 401, a.request("GET", path, "", "invalid-fictional-key", cookie).Code)
					}
					if multiple {
						w := a.request("GET", path, "", "second-key", false)
						require.Equal(t, 200, w.Code, w.Body.String())
						if endpoint == "stats" {
							require.Contains(t, w.Body.String(), `"listen_count":2`)
						} else {
							require.Contains(t, w.Body.String(), "Fictional Beta")
							require.NotContains(t, w.Body.String(), "Fictional Alpha")
						}
					}
					anonymous := 200
					if multiple {
						anonymous = 409
					} else if private {
						anonymous = 404
					}
					require.Equal(t, anonymous, a.request("GET", path, "", "", false).Code)
					session := 200
					if multiple {
						session = 409
					}
					require.Equal(t, session, a.request("GET", path, "", "", true).Code)
					for _, headers := range [][]string{{""}, {"Bearer first-key"}, {"Token"}, {"Token first-key", "Token second-key"}} {
						r := httptest.NewRequest("GET", path, nil)
						r.Header["Authorization"] = headers
						r.AddCookie(&http.Cookie{Name: "tunetrail_session", Value: a.cookie})
						w := httptest.NewRecorder()
						a.router.ServeHTTP(w, r)
						require.Equal(t, 401, w.Code)
					}
				}
				require.NoError(t, a.store.Exec("DELETE FROM api_keys WHERE key='first-key'"))
				for _, endpoint := range []string{"stats", "listens"} {
					require.Equal(t, 401, a.request("GET", "/apis/tunetrail/v1/"+endpoint, "", "first-key", true).Code)
				}
			})
		}
	}
}

// TestPlayerHistoryReadGrantCannotReachOtherRoutes prevents the two read grants from reaching other routes.
func TestPlayerHistoryReadGrantCannotReachOtherRoutes(t *testing.T) {
	a := newProfileTestApp(t)
	require.NoError(t, a.store.Exec("UPDATE listening_profiles SET require_login=1"))
	for _, endpoint := range []string{"stats", "listens", "top/tracks", "now-playing"} {
		require.Equal(t, 404, a.request("GET", "/apis/tunetrail/v1/profiles/second/"+endpoint, "", "first-key", false).Code)
		require.Equal(t, 404, a.request("GET", "/apis/tunetrail/v1/profiles/default/"+endpoint, "", "first-key", false).Code)
	}
	for _, endpoint := range []string{"export"} {
		require.Equal(t, 409, a.request("GET", "/apis/tunetrail/v1/"+endpoint, "", "first-key", false).Code)
	}
	for _, method := range []string{"POST", "DELETE"} {
		require.Equal(t, 404, a.request(method, "/apis/web/v1/listens", "{}", "first-key", false).Code)
	}
}
