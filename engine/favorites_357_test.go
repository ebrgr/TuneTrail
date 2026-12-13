package engine

import (
	"fmt"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestFavoriteListReturn357 exercises the real router, persistence and safe list returns.
func TestFavoriteListReturn357(t *testing.T) {
	a := taskApp139(t)
	require.NoError(t, a.store.Exec(`INSERT INTO listens(profile_id,track_id,listened_at) VALUES(2,12,101)`))
	path := "/second/favorite/12"
	list := "/second/listens?period=all_time&page=2&limit=1&tz=UTC"
	for _, score := range []string{"1", "0"} {
		w := taskRequest139(a, "POST", path, a.cookie, url.Values{"score": {score}, "return": {list}}, nil)
		require.Equal(t, 303, w.Code, w.Body.String())
		require.Equal(t, list, w.Header().Get("Location"))
		page := taskRequest139(a, "GET", list, a.cookie, nil, nil)
		require.Equal(t, 200, page.Code)
		require.Contains(t, page.Body.String(), `action="/second/favorite/12"`)
		label := "Add favorite"
		if score == "1" {
			label = "Remove favorite"
		}
		require.Contains(t, page.Body.String(), label)
	}
	for _, target := range []string{"", "https://evil.example", "//evil.example", "/\\evil.example", "/%2f%2fevil.example", "/second/favorite/12", "/third/listens", "/second/listens?next=https://evil.example", "/second/listens#bad"} {
		w := taskRequest139(a, "POST", path, a.cookie, url.Values{"score": {"1"}, "return": {target}}, nil)
		require.Equal(t, 303, w.Code, w.Body.String())
		require.Equal(t, "/second/track/12", w.Header().Get("Location"), target)
	}
	for _, cookie := range []string{"", ordinarySession161(t, a)} {
		w := taskRequest139(a, "POST", path, cookie, url.Values{"score": {"0"}, "return": {list}}, nil)
		require.Equal(t, 404, w.Code)
		page := taskRequest139(a, "GET", list, cookie, nil, nil)
		require.NotContains(t, page.Body.String(), `action="/second/favorite/`)
	}
	w := taskRequest139(a, "POST", path, a.cookie, url.Values{"score": {"0"}, "return": {list}}, map[string]string{"Origin": "https://evil.example"})
	require.Equal(t, 403, w.Code)
}

// TestFavoriteOwner357 offers the same list action to an ordinary profile owner.
func TestFavoriteOwner357(t *testing.T) {
	a := taskApp139(t)
	cookie, profile := owner160(t, a)
	require.NoError(t, a.store.Exec(fmt.Sprintf("INSERT INTO listens(profile_id,track_id,listened_at) VALUES(%d,12,100)", profile.ID)))
	list := "/" + profile.Slug + "/listens?period=all_time&tz=UTC"
	page := taskRequest139(a, "GET", list, cookie, nil, nil)
	require.Equal(t, 200, page.Code)
	require.Contains(t, page.Body.String(), `action="/`+profile.Slug+`/favorite/12"`)
	w := taskRequest139(a, "POST", "/"+profile.Slug+"/favorite/12", cookie, url.Values{"score": {"1"}, "return": {list}}, nil)
	require.Equal(t, 303, w.Code, w.Body.String())
	require.Equal(t, list, w.Header().Get("Location"))
	page = taskRequest139(a, "GET", list, cookie, nil, nil)
	require.Contains(t, page.Body.String(), "Remove favorite")
}
