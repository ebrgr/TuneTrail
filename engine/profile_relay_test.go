package engine

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ebrgr/TuneTrail/internal/relay"
	"github.com/stretchr/testify/require"
)

// TestProfileRelayAdministration covers the session-based relay contract at TuneTrail URLs.
func TestProfileRelayAdministration(t *testing.T) {
	a := newProfileTestApp(t)
	path := "/apis/tunetrail/v1/profiles/default/relay"
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		require.Equal(t, "GET", r.Method)
		require.Equal(t, "/1/validate-token", r.URL.Path)
		require.Empty(t, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		switch r.Header.Get("Authorization") {
		case "Token external-token":
			fmt.Fprint(w, `{"valid":true,"user_name":"external-user"}`)
		case "Token redirect":
			http.Redirect(w, r, serverURLPlaceholder, http.StatusFound)
		case "Token invalid-json":
			fmt.Fprint(w, `not json`)
		default:
			fmt.Fprint(w, `{"valid":false}`)
		}
	}))
	defer server.Close()
	body := fmt.Sprintf(`{"url":%q,"token":"external-token"}`, server.URL+"/1/")
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		require.Equal(t, 401, a.request(method, path, body, "first-key", false).Code)
	}
	require.Equal(t, 401, a.request("POST", path+"/test", body, "first-key", false).Code)
	require.Zero(t, calls.Load())
	w := a.request("GET", path, "", "", true)
	require.Equal(t, 200, w.Code)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	require.JSONEq(t, `{"enabled":false,"url":""}`, w.Body.String())
	// Without the global options, nothing reaches a local HTTP server, saved or not (ISSUE-268).
	require.Equal(t, 502, a.request("POST", path+"/test", body, "", true).Code)
	require.Equal(t, 204, a.request("PUT", path, body, "", true).Code)
	require.Equal(t, 502, a.request("POST", path+"/test", body, "", true).Code)
	require.Zero(t, calls.Load())
	// A permission saved by an earlier version still applies.
	host := strings.TrimPrefix(server.URL, "http://")
	require.NoError(t, a.store.SetRelayPermission(t.Context(), 1, relay.Permission{HostPort: host, HTTP: true}))
	require.NoError(t, a.store.SetRelayPermission(t.Context(), 1, relay.Permission{HostPort: host, Private: true, Prefix: netip.MustParsePrefix("127.0.0.1/32")}))
	w = a.request("POST", path+"/test", body, "", true)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "external-user")
	require.NotContains(t, w.Body.String(), "external-token")
	w = a.request("GET", path, "", "", true)
	require.JSONEq(t, fmt.Sprintf(`{"enabled":true,"url":%q}`, server.URL+"/1"), w.Body.String())
	require.NoError(t, a.store.DisableProfileRelay(t.Context(), 1))
	w = a.request("GET", path, "", "", true)
	require.JSONEq(t, fmt.Sprintf(`{"enabled":false,"url":%q}`, server.URL+"/1"), w.Body.String())
	w = a.request("GET", "/apis/tunetrail/v1/profiles/second/relay", "", "", true)
	require.JSONEq(t, `{"enabled":false,"url":""}`, w.Body.String())
	for _, token := range []string{"invalid", "redirect", "invalid-json"} {
		changed := strings.Replace(body, "external-token", token, 1)
		require.Equal(t, 204, a.request("PUT", path, changed, "", true).Code)
		w = a.request("POST", path+"/test", changed, "", true)
		require.Equal(t, 502, w.Code, token)
	}
	for _, bad := range []string{`{`, `{"url":"file:///tmp/test","token":"x"}`, `{"url":"https://example.com/1?token=x","token":"x"}`, `{"url":"https://example.com/1","token":""}`} {
		require.Equal(t, 400, a.request("PUT", path, bad, "", true).Code)
		require.Equal(t, 400, a.request("POST", path+"/test", bad, "", true).Code)
	}
	require.Equal(t, 204, a.request("DELETE", path, "", "", true).Code)
	w = a.request("GET", path, "", "", true)
	require.JSONEq(t, `{"enabled":false,"url":""}`, w.Body.String())
}

const serverURLPlaceholder = "https://example.invalid/never-forward-token"
