package adminui_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/admin"
	"github.com/ebrgr/TuneTrail/internal/adminui"
	"github.com/ebrgr/TuneTrail/internal/adminweb"
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/db/sqlite"
	"github.com/ebrgr/TuneTrail/internal/i18n"
	"github.com/ebrgr/TuneTrail/internal/models"
	"github.com/ebrgr/TuneTrail/internal/reconciliation"
	"github.com/stretchr/testify/require"
)

// TestReconciliationAccountJourney087 uses only httptest, an in-memory store and synthetic exports.
func TestReconciliationAccountJourney087(t *testing.T) {
	ctx := t.Context()
	s, err := sqlite.NewInMemory()
	require.NoError(t, err)
	defer s.Close(ctx)
	root, err := s.SaveUser(ctx, db.SaveUserOpts{Username: "fictional-root", Password: "synthetic-password", Role: models.UserRoleAdmin})
	require.NoError(t, err)
	owner, err := s.SaveUser(ctx, db.SaveUserOpts{Username: "fictional-owner", Password: "synthetic-password"})
	require.NoError(t, err)
	profiles, err := s.ListListeningProfiles(ctx)
	require.NoError(t, err)
	var rootP, ownerP models.ListeningProfile
	for _, p := range profiles {
		if p.UserID == root.ID {
			rootP = p
		}
		if p.UserID == owner.ID {
			ownerP = p
		}
	}
	require.Positive(t, rootP.ID)
	require.Positive(t, ownerP.ID)
	rootSession, err := admin.Login(ctx, s, "fictional-root", "synthetic-password", false)
	require.NoError(t, err)
	ownerSession, err := admin.Login(ctx, s, "fictional-owner", "synthetic-password", false)
	require.NoError(t, err)
	rootCookie := &http.Cookie{Name: adminweb.SessionCookie, Value: rootSession.ID.String()}
	ownerCookie := &http.Cookie{Name: adminweb.SessionCookie, Value: ownerSession.ID.String()}
	var zipData bytes.Buffer
	z := zip.NewWriter(&zipData)
	f, err := z.Create("listens/2024/01.jsonl")
	require.NoError(t, err)
	for i := range 61 {
		_, err = fmt.Fprintf(f, "{\"listened_at\":%d,\"track_metadata\":{\"artist_name\":\"Fictional artist\",\"track_name\":\"Fictional song %d\",\"additional_info\":{\"submission_client\":\"Spotify\"}}}\n", 1700000000+i, i)
		require.NoError(t, err)
	}
	require.NoError(t, z.Close())
	remoteCalls := 0
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteCalls++
		require.Equal(t, "Token synthetic-placeholder", r.Header.Get("Authorization"))
		require.Empty(t, r.URL.RawQuery)
		switch r.URL.Path {
		case "/validate-token":
			fmt.Fprint(w, `{"valid":true,"user_name":"fictional-lb"}`)
		case "/export/list":
			fmt.Fprint(w, `[]`)
		case "/export/":
			fmt.Fprint(w, `{"export_id":12,"status":"completed"}`)
		case "/export/12/download":
			w.Header().Set("Content-Type", "application/zip")
			_, err := w.Write(zipData.Bytes())
			require.NoError(t, err)
		default:
			t.Errorf("unexpected remote route %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer remote.Close()
	catalog, err := i18n.Load("../../langs")
	require.NoError(t, err)
	h, err := adminui.New(s, adminui.Options{Languages: catalog, DisableRateLimit: true, RequireSubmissionToken: true, ReconciliationRoot: t.TempDir(), ReconciliationClient: reconciliation.Client{Base: remote.URL}, Now: func() time.Time { return time.Unix(1800000000, 0) }})
	require.NoError(t, err)
	request := func(method, path string, form url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		r.AddCookie(&http.Cookie{Name: "tunetrail_language", Value: "pt-BR"})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
		return w
	}
	field := func(w *httptest.ResponseRecorder, name string) string {
		t.Helper()
		m := regexp.MustCompile(`name="` + name + `" value="([^"]*)"`).FindStringSubmatch(w.Body.String())
		require.Len(t, m, 2, w.Body.String())
		return m[1]
	}
	post := func(op, page string, values url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		v := request("GET", page, nil, cookie)
		require.Equal(t, 200, v.Code, v.Body.String())
		values.Set("csrf_token", field(v, "csrf_token"))
		values.Set("submission_token", field(v, "submission_token"))
		values.Set("profile_slug", rootP.Slug)
		return request("POST", fmt.Sprintf("/admin/profile/%d/reconciliation/%s", rootP.ID, op), values, cookie)
	}
	page := request("GET", "/account/reconciliation", nil, rootCookie)
	require.Equal(t, 200, page.Code)
	require.Contains(t, page.Body.String(), "Conciliação Listenbrainz")
	require.Contains(t, page.Body.String(), "/account/relay?return=reconciliation")
	require.Zero(t, remoteCalls)
	// A user cannot inspect or mutate another account's reconciliation.
	denied := request("GET", fmt.Sprintf("/admin/profile/%d/reconciliation", rootP.ID), nil, ownerCookie)
	require.Equal(t, 403, denied.Code)
	denied = request("POST", fmt.Sprintf("/admin/profile/%d/reconciliation/start", rootP.ID), url.Values{}, ownerCookie)
	require.Equal(t, 403, denied.Code)
	require.Zero(t, remoteCalls)
	// The normal relay save retains its enabled behavior and returns to the requested tab.
	relay := request("GET", "/account/relay?return=reconciliation", nil, rootCookie)
	saved := request("POST", fmt.Sprintf("/admin/profile/%d/relay/save", rootP.ID), url.Values{"csrf_token": {field(relay, "csrf_token")}, "submission_token": {field(relay, "submission_token")}, "profile_slug": {rootP.Slug}, "url": {reconciliation.APIBase}, "token": {"synthetic-placeholder"}, "reconcile_return": {"1"}}, rootCookie)
	require.Equal(t, 303, saved.Code, saved.Body.String())
	require.Equal(t, "/account/reconciliation", saved.Header().Get("Location"))
	require.Zero(t, remoteCalls)
	missingCSRF := request("POST", fmt.Sprintf("/admin/profile/%d/reconciliation/start", rootP.ID), url.Values{"profile_slug": {rootP.Slug}}, rootCookie)
	require.Equal(t, 403, missingCSRF.Code)
	started := post("start", "/account/reconciliation", url.Values{}, rootCookie)
	require.Equal(t, 303, started.Code, started.Body.String())
	page = request("GET", "/account/reconciliation?page=2", nil, rootCookie)
	require.Equal(t, 200, page.Code, page.Body.String())
	require.Contains(t, page.Body.String(), "61 resultados")
	require.Contains(t, page.Body.String(), "Página 2 / 2")
	require.NotContains(t, page.Body.String(), "synthetic-placeholder")
	// Excluding one visible row persists when the next page/filter is loaded.
	picks := regexp.MustCompile(`name="pick-\d+" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
	require.Len(t, picks, 2)
	excluded := post("selection", "/account/reconciliation?page=2", url.Values{"job": {field(page, "job")}, "exclude": {picks[1]}}, rootCookie)
	require.Equal(t, 303, excluded.Code, excluded.Body.String())
	confirmation := request("GET", "/account/reconciliation?origin=NoSuchClient&confirm=1", nil, rootCookie)
	require.Equal(t, 200, confirmation.Code)
	require.Contains(t, confirmation.Body.String(), "Importar todos (60)")
	imported := post("import", "/account/reconciliation?confirm=1", url.Values{"job": {field(confirmation, "job")}, "consent": {field(confirmation, "consent")}}, rootCookie)
	require.Equal(t, 303, imported.Code, imported.Body.String())
	for range 60 {
		_, err := s.ResolveNextIngest(ctx, nil)
		require.NoError(t, err)
	}
	result := request("GET", "/account/reconciliation", nil, rootCookie)
	require.Equal(t, 200, result.Code)
	require.Contains(t, result.Body.String(), "Resultado da importação")
	// The operated context shares the tab but resolves its target independently of the session owner.
	operated := request("GET", fmt.Sprintf("/admin/profile/%d/reconciliation", ownerP.ID), nil, rootCookie)
	require.Equal(t, 200, operated.Code)
	require.Contains(t, operated.Body.String(), "fictional-owner")
	require.NotContains(t, result.Body.String(), "Token synthetic-placeholder")
}
