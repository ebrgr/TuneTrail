package engine

// Session cookie rename (ISSUE-111, phase B2): only tunetrail_session is accepted.
// By user decision there is no koito_session fallback; administrators sign in
// again once after upgrading.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// asUser requests /apis/tunetrail/v1/profiles/default/relay/permissions with a raw Cookie header.
func asUser(a *profileTestApp, cookie string) int {
	r := httptest.NewRequest("PUT", "http://koito.test/apis/tunetrail/v1/profiles/default/relay/permissions", strings.NewReader(`{"host_port":"example.org:80","allow_http":true}`))
	r.Header.Set("Cookie", cookie)
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, r)
	return w.Code
}

func TestOnlyCurrentSessionCookieAuthenticates(t *testing.T) {
	a := newProfileTestApp(t)
	require.Equal(t, http.StatusNoContent, asUser(a, "tunetrail_session="+a.cookie))
	require.Equal(t, http.StatusUnauthorized, asUser(a, "koito_session="+a.cookie), "the legacy cookie must be ignored")
}

func TestLoginSetsOnlyCurrentCookie(t *testing.T) {
	a := newProfileTestApp(t)
	w := signIn128(t, a, "administrator", "test-password", "")
	require.Equal(t, http.StatusSeeOther, w.Code)
	require.Equal(t, "tunetrail_session", sessionCookie332(t, w).Name)
	require.NotContains(t, strings.Join(w.Result().Header.Values("Set-Cookie"), ";"), "koito")
}
