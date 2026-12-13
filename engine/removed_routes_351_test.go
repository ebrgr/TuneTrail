package engine

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// checkRetiredRoutes351 also runs in the CORS-enabled ISSUE-345 subprocess.
func checkRetiredRoutes351(t *testing.T, a *profileTestApp) {
	t.Helper()
	paths := []string{"summary", "search", "first-activity", "relay", "relay/test"}
	for _, kind := range []string{"artist", "album", "track"} {
		for _, suffix := range []string{"", "/aliases", "/interest"} {
			paths = append(paths, kind+"/1"+suffix)
		}
		if kind != "artist" {
			paths = append(paths, kind+"/1/artists")
		}
	}
	require.Len(t, paths, 16) // Four relay operations share two paths; fourteen reads have distinct paths.
	for _, slug := range []string{"default", "empty", "missing"} {
		for _, path := range paths {
			for _, method := range []string{"GET", "HEAD", "OPTIONS", "PUT", "DELETE", "POST", "PATCH"} {
				for _, suffix := range []string{"", "/", "?period=all_time"} {
					for _, origin := range []string{"", "http://koito.test", "https://dashboard.example", "https://foreign.invalid"} {
						for _, cookie := range []string{"", a.cookie} {
							r := httptest.NewRequest(method, "http://koito.test/apis/tunetrail/v1/profiles/"+slug+"/"+path+suffix, strings.NewReader(`{}`))
							r.Header.Set("Origin", origin)
							r.Header.Set("Access-Control-Request-Method", "GET")
							r.Header.Set("Authorization", "Token first-key")
							if cookie != "" {
								r.AddCookie(&http.Cookie{Name: "tunetrail_session", Value: cookie})
							}
							w := httptest.NewRecorder()
							a.router.ServeHTTP(w, r)
							require.Equal(t, 404, w.Code, method+" "+r.URL.String())
							require.Empty(t, w.Header().Get("Location"))
						}
					}
				}
			}
		}
	}
}

// TestRetiredProfileRoutes351 proves removal is independent of profile and credentials.
func TestRetiredProfileRoutes351(t *testing.T) {
	a := newProfileTestApp(t)
	checkRetiredRoutes351(t, a)
}
