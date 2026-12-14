package engine

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRetiredWebReadsKeepBrowserHistoryAvailable keeps the Koito probe retired without removing browser history pages.
func TestRetiredWebReadsKeepBrowserHistoryAvailable(t *testing.T) {
	a := newProfileTestApp(t)
	for _, method := range []string{"GET", "OPTIONS"} {
		w := a.request(method, "/apis/web/v1/stats", "", "first-key", true)
		require.Equal(t, 404, w.Code)
		require.Empty(t, w.Header().Get("Location"))
	}
	w := a.request("GET", "/apis/web/v1/listens", "", "first-key", true)
	require.Equal(t, 404, w.Code)
	require.Empty(t, w.Header().Get("Location"))
	for _, method := range []string{"POST", "DELETE"} {
		require.Equal(t, 404, a.request(method, "/apis/web/v1/listens", "{}", "first-key", false).Code)
	}
	for _, path := range []string{"/default/listens", "/second/listens"} {
		page := a.request("GET", path, "", "", false)
		require.Equal(t, 200, page.Code, page.Body.String())
		require.Contains(t, page.Header().Get("Content-Type"), "text/html")
	}
	require.NoError(t, a.store.Exec("DELETE FROM listening_profiles WHERE id<>1"))
	page := a.request("GET", "/listens", "", "", false)
	// The unscoped browser entry keeps its existing redirect to the profile page.
	require.Equal(t, 302, page.Code)
	require.Equal(t, "/default/listens", page.Header().Get("Location"))
	page = a.request("GET", page.Header().Get("Location"), "", "", false)
	require.Equal(t, 200, page.Code, page.Body.String())
	require.Contains(t, page.Header().Get("Content-Type"), "text/html")
}
