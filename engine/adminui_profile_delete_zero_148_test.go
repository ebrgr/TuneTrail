package engine

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestProfileDeleteZeroCount148 disables the confirmation and states the absence of listens when the
// reviewed count is 0, identically on the full page and the dialog fragment, without JavaScript.
func TestProfileDeleteZeroCount148(t *testing.T) {
	a := taskApp139(t)
	base := "/default/manage/track/12" // profile "default" has no listens
	page := taskRequest139(a, "GET", base+"/delete", a.cookie, nil, nil)
	require.Equal(t, 200, page.Code, page.Body.String())
	body := page.Body.String()
	require.Contains(t, body, `data-delete-count="0"`)
	require.Contains(t, body, `<button class="account-action" type="submit" disabled>Delete listens</button>`)
	require.Contains(t, body, "There are no listens to remove.")
	require.NotContains(t, body, "This cannot be undone")
	require.Contains(t, body, "data-task-cancel")
	// The dialog fragment renders the same disabled state server-side.
	dialog := taskRequest139(a, "GET", base+"/delete?partial=1", a.cookie, nil,
		map[string]string{"X-TuneTrail-Partial": "1", "X-TuneTrail-Dialog": "1"})
	require.Equal(t, 200, dialog.Code, dialog.Body.String())
	require.Equal(t, "task", dialog.Header().Get("X-TuneTrail-Fragment"))
	require.Contains(t, dialog.Body.String(), `<button class="account-action" type="submit" disabled>`)
	require.Contains(t, dialog.Body.String(), "There are no listens to remove.")
	// The pt-BR label reads capitalized like its neighbours.
	pt := httptest.NewRequest("GET", "http://koito.test"+base+"/delete", nil)
	pt.AddCookie(&http.Cookie{Name: "tunetrail_session", Value: a.cookie})
	pt.AddCookie(&http.Cookie{Name: "tunetrail_language", Value: "pt-BR"})
	ptW := httptest.NewRecorder()
	a.router.ServeHTTP(ptW, pt)
	require.Equal(t, 200, ptW.Code)
	require.Contains(t, ptW.Body.String(), "Não há reproduções para remover.")
	require.Contains(t, ptW.Body.String(), `<button class="account-action" type="submit" disabled>`)
	// A forged confirmation of a real zero-count review deletes nothing: the server consumes the
	// reviewed plan and the one-use ticket and commits a no-op delete (harmless handling).
	v := url.Values{"profile_id": {"1"}, "profile_slug": {"default"}, "confirm": {"1"}}
	for _, name := range []string{"csrf_token", "submission_token", "plan"} {
		v.Set(name, taskField139(t, page, name))
	}
	post := taskRequest139(a, "POST", base+"/confirm", a.cookie, v, nil)
	require.Equal(t, 303, post.Code, post.Body.String())
	require.Equal(t, "/default", post.Header().Get("Location"))
	require.Equal(t, "0", post.Header().Get("X-TuneTrail-Deleted-Listens"))
	var n int
	require.NoError(t, a.store.QueryRow(`SELECT count(*) FROM listens WHERE profile_id=1`).Scan(&n))
	require.Zero(t, n)
	// The consumed plan and ticket refuse a replay outright.
	require.Equal(t, 409, taskRequest139(a, "POST", base+"/confirm", a.cookie, v, nil).Code)
	require.NoError(t, a.store.QueryRow(`SELECT count(*) FROM listens WHERE profile_id=1`).Scan(&n))
	require.Zero(t, n)
}

// TestProfileDeletePositiveCount148 keeps the enabled button and the unchanged deletion flow when
// the reviewed count is greater than 0.
func TestProfileDeletePositiveCount148(t *testing.T) {
	a := taskApp139(t)
	base := "/second/manage/track/12" // one listen on track 12
	w := taskRequest139(a, "GET", base+"/delete", a.cookie, nil, nil)
	require.Equal(t, 200, w.Code, w.Body.String())
	body := w.Body.String()
	require.Contains(t, body, `data-delete-count="1"`)
	require.Contains(t, body, `<button class="account-action" type="submit">Delete listens</button>`)
	require.NotContains(t, body, "There are no listens to remove.")
	require.Contains(t, body, "This cannot be undone")
	v := url.Values{"profile_id": {"2"}, "profile_slug": {"second"}, "confirm": {"1"}}
	for _, name := range []string{"csrf_token", "submission_token", "plan"} {
		v.Set(name, taskField139(t, w, name))
	}
	post := taskRequest139(a, "POST", base+"/confirm", a.cookie, v, nil)
	require.Equal(t, 303, post.Code, post.Body.String())
	require.Equal(t, "1", post.Header().Get("X-TuneTrail-Deleted-Listens"))
	var n int
	require.NoError(t, a.store.QueryRow(`SELECT count(*) FROM listens WHERE profile_id=2 AND track_id=12`).Scan(&n))
	require.Zero(t, n)
}
