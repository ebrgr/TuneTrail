package engine

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestProfileNavigationISSUE267 guards ISSUE-267: the sidebar's first icon is a plain link to
// the full profile list, and the header avatar always opens the picker, signed in or not.
func TestProfileNavigationISSUE267(t *testing.T) {
	a := newProfileTestApp(t)
	switchLink := regexp.MustCompile(`<a class="profile-switch"[^>]*>`)
	firstIcon := regexp.MustCompile(`<div class="nav-profile">\s*<a [^>]*>`)
	for name, signedIn := range map[string]bool{"signed in": true, "visitor": false} {
		r := a.request(http.MethodGet, "/default", "", "", signedIn)
		require.Equal(t, http.StatusOK, r.Code, name)
		body := r.Body.String()

		icon := firstIcon.FindString(body)
		require.NotEmpty(t, icon, name)
		require.Contains(t, icon, `href="/"`, name)
		require.NotContains(t, icon, "data-dialog", name)

		avatar := switchLink.FindString(body)
		require.NotEmpty(t, avatar, name)
		require.Contains(t, avatar, `href="/"`, name) // no-JS fallback: the full list
		require.Contains(t, avatar, `data-dialog="profiles-dialog"`, name)
		require.NotContains(t, strings.ReplaceAll(body[strings.Index(body, `class="profile-header"`):], "\n", " ")[:600], "/account/profile", name)
	}
}
