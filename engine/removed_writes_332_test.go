package engine

import (
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestRemovedWebRoutes332 covers every retired route, including shared GET paths and trailing slashes.
func TestRemovedWebRoutes332(t *testing.T) {
	a := newProfileTestApp(t)
	routes := []struct{ method, path string }{
		{"POST", "/login"}, {"POST", "/logout"}, {"GET", "/user"}, {"PATCH", "/user"},
		{"POST", "/profiles"}, {"PATCH", "/profiles/default"}, {"DELETE", "/profiles/default"},
		{"GET", "/profiles/default/management"}, {"PUT", "/profiles/default/avatar"}, {"DELETE", "/profiles/default/avatar"}, {"POST", "/profiles/default/import"}, {"DELETE", "/data"},
	}
	for _, prefix := range []string{"", "/profiles/default"} {
		routes = append(routes, struct{ method, path string }{"POST", prefix + "/listens"}, struct{ method, path string }{"DELETE", prefix + "/listens"})
		for _, op := range []struct{ method, suffix string }{{"GET", ""}, {"POST", ""}, {"PATCH", "/1"}, {"DELETE", "/1"}} {
			routes = append(routes, struct{ method, path string }{op.method, prefix + "/user/apikeys" + op.suffix})
		}
	}
	for _, kind := range []string{"artist", "album", "track"} {
		for _, op := range []struct{ method, suffix string }{{"PATCH", ""}, {"DELETE", ""}, {"POST", "/merge"}, {"POST", "/aliases"}, {"DELETE", "/aliases"}, {"PATCH", "/aliases/primary"}, {"PATCH", "/image"}} {
			routes = append(routes, struct{ method, path string }{op.method, "/" + kind + "/1" + op.suffix})
		}
	}
	for _, op := range []struct{ method, path string }{{"POST", "/track/1/merge/undo"}, {"PATCH", "/album/1/artists/1"}, {"POST", "/track/1/artists"}, {"PATCH", "/track/1/artists/1"}, {"DELETE", "/track/1/artists/1"}} {
		routes = append(routes, op)
	}
	for _, route := range routes {
		t.Run(route.method+route.path, func(t *testing.T) {
			for _, cookie := range []string{"", a.cookie} {
				for _, suffix := range []string{"", "/"} {
					for _, origin := range []string{"http://koito.test", "https://foreign.invalid"} {
						req := httptest.NewRequest(route.method, "http://koito.test/apis/web/v1"+route.path+suffix, strings.NewReader("{}"))
						req.Header.Set("Origin", origin)
						req.Header.Set("Authorization", "Token first-key")
						if cookie != "" {
							req.AddCookie(&http.Cookie{Name: "tunetrail_session", Value: cookie})
						}
						w := httptest.NewRecorder()
						a.router.ServeHTTP(w, req)
						require.Equal(t, 404, w.Code, w.Body.String())
						require.Empty(t, w.Header().Get("Location"))
					}
				}
			}
		})
	}
}

// TestAdminSessionRelay332 proves the HTML-issued cookie authorizes every surviving relay route.
// JSON relay mutations retain the existing same-origin policy; HTML forms keep their CSRF tokens.
func TestAdminSessionRelay332(t *testing.T) {
	a := newProfileTestApp(t)
	login := signIn128(t, a, "administrator", "test-password", "")
	require.Equal(t, 303, login.Code)
	cookie := sessionCookie332(t, login)
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, err := w.Write([]byte(`{"valid":true,"user_name":"fixture"}`))
		require.NoError(t, err)
	}))
	defer relay.Close()
	startFixtureRelay(t, a, 1, relay.URL)
	base := "/apis/tunetrail/v1/profiles/default/relay"
	for _, tc := range []struct {
		method, suffix, body string
		status               int
	}{
		{"GET", "", "", 200}, {"PUT", "", `{"url":"https://example.org/1","token":"fictional-token"}`, 204},
		{"DELETE", "", "", 204}, {"PUT", "/permissions", `{"host_port":"example.org:80","allow_http":true}`, 204},
		{"DELETE", "/permissions", `{"host_port":"example.org:80"}`, 204}, {"POST", "/test", `{}`, 400}, {"POST", "/resume", "", 204},
	} {
		t.Run(tc.method+tc.suffix, func(t *testing.T) {
			if tc.suffix == "/resume" {
				configured := json160(a, "PUT", base, fmt.Sprintf(`{"url":%q,"token":"fictional-token"}`, relay.URL), cookie.Value, "")
				require.Equal(t, 204, configured.Code)
			}
			request := func(withCookie bool, origin, site string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(tc.method, "http://koito.test"+base+tc.suffix, strings.NewReader(tc.body))
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("Origin", origin)
				r.Header.Set("Sec-Fetch-Site", site)
				if withCookie {
					r.AddCookie(cookie)
				} else {
					r.Header.Set("Authorization", "Token first-key")
				}
				w := httptest.NewRecorder()
				a.router.ServeHTTP(w, r)
				return w
			}
			require.Equal(t, 401, request(false, "http://koito.test", "").Code)
			for _, origin := range []string{"", "http://koito.test"} {
				w := request(true, origin, "")
				require.Equal(t, tc.status, w.Code, fmt.Sprintf("%s: %s", origin, w.Body.String()))
			}
			if tc.method != "GET" {
				for _, origin := range []string{"null", "https://foreign.invalid"} {
					require.Equal(t, 403, request(true, origin, "").Code)
				}
				require.Equal(t, 403, request(true, "http://koito.test", "cross-site").Code)
			}
		})
	}
}

// TestHTMLSessionLifetimeTLS332 preserves fixed lifetimes and cookie flags after removing JSON login.
func TestHTMLSessionLifetimeTLS332(t *testing.T) {
	a := newProfileTestApp(t)
	server := httptest.NewTLSServer(a.router)
	defer server.Close()
	for _, remember := range []bool{false, true} {
		client := server.Client()
		jar, err := cookiejar.New(nil)
		require.NoError(t, err)
		client.Jar = jar
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		page, err := client.Get(server.URL + "/login")
		require.NoError(t, err)
		data, err := io.ReadAll(page.Body)
		require.NoError(t, err)
		require.NoError(t, page.Body.Close())
		token := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`).FindSubmatch(data)
		require.Len(t, token, 2)
		values := url.Values{"csrf_token": {string(token[1])}, "username": {"administrator"}, "password": {"test-password"}}
		lifetime := 24 * time.Hour
		if remember {
			values.Set("remember", "1")
			lifetime = 30 * 24 * time.Hour
		}
		before := time.Now()
		result, err := client.PostForm(server.URL+"/admin/login", values)
		require.NoError(t, err)
		require.NoError(t, result.Body.Close())
		require.Equal(t, 303, result.StatusCode)
		var session *http.Cookie
		for _, c := range result.Cookies() {
			require.NotEqual(t, "koito_session", c.Name)
			if c.Name == "tunetrail_session" {
				session = c
			}
		}
		require.NotNil(t, session)
		require.True(t, session.Secure)
		require.True(t, session.HttpOnly)
		require.Equal(t, http.SameSiteStrictMode, session.SameSite)
		require.WithinRange(t, session.Expires, before.Add(lifetime-time.Second), time.Now().Add(lifetime))
		var expiry int64
		require.NoError(t, a.store.QueryRow(`SELECT expires_at FROM sessions WHERE id=?`, session.Value).Scan(&expiry))
		require.Equal(t, session.Expires.Unix(), expiry)
	}
}
