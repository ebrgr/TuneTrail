package engine

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// submitAndResolve submits one listen with the given key and drains the resolver.
func submitAndResolve(t *testing.T, a *profileTestApp, key, track string, ts int64) {
	t.Helper()
	w := a.request("POST", "/apis/listenbrainz/1/submit-listens", listenBody("single", track, ts), key, false)
	require.Equal(t, 200, w.Code, w.Body.String())
	resolveFixtureHistory(t, a)
}

// profileSlug resolves the slug of a fixture profile, whose name the tests do not own.
func profileSlug(t *testing.T, a *profileTestApp, id int32) string {
	t.Helper()
	p, err := a.store.GetListeningProfileByID(context.Background(), id)
	require.NoError(t, err)
	return p.Slug
}

// historyListen returns the first history item of the profile, as returned by the
// GET user/{user}/listens contract, so tests delete exactly what a client read.
func historyListen(t *testing.T, a *profileTestApp, slug string) map[string]any {
	t.Helper()
	body := getJSON(t, a, "/apis/listenbrainz/1/user/"+slug+"/listens")
	listens := body["payload"].(map[string]any)["listens"].([]any)
	require.Len(t, listens, 1, body)
	return listens[0].(map[string]any)
}

// deleteBody serializes the official delete-listen payload.
func deleteBody(ts int64, msid string) string {
	return fmt.Sprintf(`{"listened_at":%d,"recording_msid":%q}`, ts, msid)
}

// scalarSQL reads one integer count through the test store.
func scalarSQL(t *testing.T, a *profileTestApp, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, a.store.QueryRow(query, args...).Scan(&n))
	return n
}

// TestListenBrainz353DeleteContract covers 200, 404, 400 and 401 responses plus the
// profile isolation and duplicate removal of POST /1/delete-listen (ISSUE-353).
func TestListenBrainz353DeleteContract(t *testing.T) {
	a := newProfileTestApp(t)
	ts := time.Now().Add(-time.Hour).Unix()

	t.Run("200 and GET round trip", func(t *testing.T) {
		slug := profileSlug(t, a, 1)
		submitAndResolve(t, a, "first-key", "Delete Me", ts)
		item := historyListen(t, a, slug)
		msid := item["recording_msid"].(string)
		w := a.request("POST", "/apis/listenbrainz/1/delete-listen", deleteBody(ts, msid), "first-key", false)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.JSONEq(t, `{"status":"ok"}`, w.Body.String())
		// The removed listen is gone from history and from persisted rows.
		body := getJSON(t, a, "/apis/listenbrainz/1/user/"+slug+"/listens")
		require.Empty(t, body["payload"].(map[string]any)["listens"].([]any))
		require.Zero(t, scalarSQL(t, a, `SELECT count(*) FROM listens WHERE profile_id=1 AND listened_at=?`, ts))
		// The accepted submission receipt cascaded away with the event.
		require.Zero(t, scalarSQL(t, a, `SELECT count(*) FROM ingest_events WHERE profile_id=1 AND listened_at=?`, ts))
		// A second delete of the same pair finds nothing: 404.
		w = a.request("POST", "/apis/listenbrainz/1/delete-listen", deleteBody(ts, msid), "first-key", false)
		require.Equal(t, 404, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), `"code":404`)
		require.Equal(t, 200, a.request("OPTIONS", "/apis/listenbrainz/1/delete-listen", "", "", false).Code)
	})

	t.Run("duplicates in the same second are all removed", func(t *testing.T) {
		submitAndResolve(t, a, "first-key", "Duplicated Track", ts+300)
		item := historyListen(t, a, profileSlug(t, a, 1))
		msid := item["recording_msid"].(string)
		// Two more events share the same track and second, as legitimate imports would.
		require.NoError(t, a.store.Exec(`INSERT INTO listens(profile_id,track_id,listened_at,client,origin)
			SELECT profile_id,track_id,listened_at,'contract','manual' FROM listens
			WHERE profile_id=1 AND listened_at=? LIMIT 1`, ts+300))
		require.NoError(t, a.store.Exec(`INSERT INTO listens(profile_id,track_id,listened_at,client,origin)
			SELECT profile_id,track_id,listened_at,'contract','manual' FROM listens
			WHERE profile_id=1 AND listened_at=? LIMIT 1`, ts+300))
		require.Equal(t, 3, scalarSQL(t, a, `SELECT count(*) FROM listens WHERE profile_id=1 AND listened_at=?`, ts+300))
		w := a.request("POST", "/apis/listenbrainz/1/delete-listen", deleteBody(ts+300, msid), "first-key", false)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.Zero(t, scalarSQL(t, a, `SELECT count(*) FROM listens WHERE profile_id=1 AND listened_at=?`, ts+300))
	})

	t.Run("profile isolation", func(t *testing.T) {
		other := time.Now().Add(-30 * time.Minute).Unix()
		submitAndResolve(t, a, "second-key", "Private Track", other)
		item := historyListen(t, a, profileSlug(t, a, 2))
		msid := item["recording_msid"].(string)
		// The first profile's key cannot reach the second profile's listen: no
		// candidate exists in its own history, so the request reports 404 and the
		// second profile keeps the listen.
		w := a.request("POST", "/apis/listenbrainz/1/delete-listen", deleteBody(other, msid), "first-key", false)
		require.Equal(t, 404, w.Code, w.Body.String())
		require.Equal(t, 1, scalarSQL(t, a, `SELECT count(*) FROM listens WHERE profile_id=2 AND listened_at=?`, other))
		// The owning key deletes it and nothing else.
		w = a.request("POST", "/apis/listenbrainz/1/delete-listen", deleteBody(other, msid), "second-key", false)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.Zero(t, scalarSQL(t, a, `SELECT count(*) FROM listens WHERE profile_id=2 AND listened_at=?`, other))
	})

	t.Run("400 invalid fields", func(t *testing.T) {
		msid := "d23f4719-9212-49f0-ad08-ddbfbfc50d6f"
		for name, tc := range map[string]struct {
			body string
			want string
		}{
			"missing timestamp":   {`{"recording_msid":"` + msid + `"}`, "Listen timestamp missing."},
			"null timestamp":      {`{"listened_at":null,"recording_msid":"` + msid + `"}`, "Listen timestamp missing."},
			"string timestamp":    {`{"listened_at":"abc","recording_msid":"` + msid + `"}`, "Listen timestamp invalid."},
			"float timestamp":     {`{"listened_at":12.5,"recording_msid":"` + msid + `"}`, "Listen timestamp invalid."},
			"oversized timestamp": {fmt.Sprintf(`{"listened_at":%s,"recording_msid":"%s"}`, "99999999999999999999999999999999999999", msid), "Listen timestamp invalid."},
			"missing msid":        {`{"listened_at":1700000000}`, "Recording MSID missing."},
			"null msid":           {`{"listened_at":1700000000,"recording_msid":null}`, "Recording MSID missing."},
			"malformed msid":      {`{"listened_at":1700000000,"recording_msid":"not-a-uuid"}`, "Recording MSID format invalid."},
			"nil msid":            {`{"listened_at":1700000000,"recording_msid":"00000000-0000-0000-0000-000000000000"}`, "Recording MSID format invalid."},
			"unknown field":       {`{"listened_at":1700000000,"recording_msid":"` + msid + `","extra":1}`, "Invalid JSON document submitted"},
			"empty body":          {``, "Invalid JSON document submitted"},
			"extra json document": {`{"listened_at":1700000000,"recording_msid":"` + msid + `"}{}`, "Invalid JSON document submitted"},
		} {
			t.Run(name, func(t *testing.T) {
				w := a.request("POST", "/apis/listenbrainz/1/delete-listen", tc.body, "first-key", false)
				require.Equal(t, 400, w.Code, w.Body.String())
				require.Contains(t, w.Body.String(), tc.want)
			})
		}
	})

	t.Run("401 invalid key", func(t *testing.T) {
		for name, key := range map[string]string{"absent": "", "unknown": "unknown-key"} {
			t.Run(name, func(t *testing.T) {
				w := a.request("POST", "/apis/listenbrainz/1/delete-listen", `{"listened_at":1700000000,"recording_msid":"d23f4719-9212-49f0-ad08-ddbfbfc50d6f"}`, key, false)
				require.Equal(t, 401, w.Code, w.Body.String())
			})
		}
	})
}
