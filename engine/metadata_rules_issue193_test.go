package engine

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/admin"
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/ingest"
	"github.com/ebrgr/TuneTrail/internal/models"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// rulesForm193 reads the session tokens of the rules tab and fills them with the given fields.
func rulesForm193(t *testing.T, a *profileTestApp, cookie, slug string, fields ...string) url.Values {
	t.Helper()
	page := taskRequest139(a, "GET", "/account/rules", cookie, nil, nil)
	require.Equal(t, 200, page.Code, page.Body.String())
	form := url.Values{"csrf_token": {taskField139(t, page, "csrf_token")}, "submission_token": {taskField139(t, page, "submission_token")},
		"profile_slug": {slug}}
	for i := 0; i+1 < len(fields); i += 2 {
		form.Set(fields[i], fields[i+1])
	}
	return form
}

func suffixRule193(pattern string) []string {
	return []string{"field", "title", "operation", "suffix", "pattern", pattern, "replacement", "", "origin", ""}
}

// TestMetadataRulesOwnerFlow193 creates, previews, turns on, orders and deletes a rule with plain forms,
// and corrects a listen sent through the player API.
func TestMetadataRulesOwnerFlow193(t *testing.T) {
	a := taskApp139(t)
	owner, p := owner160(t, a)
	_, err := a.store.SaveApiKey(t.Context(), db.SaveApiKeyOpts{Key: "owner193-key", ProfileID: p.ID})
	require.NoError(t, err)
	send := func(track string, stamp int64) {
		t.Helper()
		w := a.request("POST", "/apis/listenbrainz/1/submit-listens", listenBody("single", track, stamp), "owner193-key", false)
		require.Equal(t, 200, w.Code, w.Body.String())
		resolveFixtureHistory(t, a)
	}
	stamp := time.Now().Add(-time.Hour).Unix()
	send("First [Official Video]", stamp)
	route := fmt.Sprintf("/admin/profile/%d/rules/", p.ID)
	post := func(action string, fields ...string) *httptest.ResponseRecorder {
		t.Helper()
		return taskRequest139(a, "POST", route+action, owner, rulesForm193(t, a, owner, p.Slug, fields...), nil)
	}
	rules := func() []ingest.Rule {
		t.Helper()
		stored, err := a.store.MetadataRules(t.Context(), p.ID)
		require.NoError(t, err)
		return stored
	}

	out := post("save", suffixRule193(" [Official Video]")...)
	require.Equal(t, 303, out.Code, out.Body.String())
	require.Equal(t, "/account/rules", out.Header().Get("Location"))
	rule := rules()[0]
	require.False(t, rule.Active)
	require.Equal(t, " [Official Video]", rule.Pattern, "spaces are part of the text")
	page := taskRequest139(a, "GET", "/account/rules", owner, nil, nil).Body.String()
	require.Contains(t, page, "Rule saved. A new or changed rule is off")
	require.Contains(t, page, `<samp class="rules-text"> [Official Video]</samp>`)
	require.Contains(t, page, "The catalog is shared")
	require.Contains(t, page, fmt.Sprintf(`href="/account/rules?preview=%d#rules-preview"`, rule.ID))
	require.Contains(t, page, `<option value="`)
	section := page[strings.Index(page, `class="metadata-rules"`):strings.Index(page, "</main>")]
	require.NotContains(t, section, "data-enhance", "the tab works without scripts")
	require.NotContains(t, section, "<script")
	for _, form := range regexp.MustCompile(`(?s)<form\b[^>]*>.*?</form>`).FindAllString(section, -1) {
		require.Contains(t, form, `method="post"`)
		require.Contains(t, form, `name="csrf_token"`)
	}

	preview := taskRequest139(a, "GET", fmt.Sprintf("/account/rules?preview=%d", rule.ID), owner, nil, nil)
	require.Equal(t, 200, preview.Code, preview.Body.String())
	body := preview.Body.String()
	for _, want := range []string{`id="rules-preview"`, "Rules that are on, plus rule 1.", "Nothing is saved", "Listens read: 1.",
		"Matched by a rule: 1.", `<samp class="rules-text">First [Official Video]</samp>`, `<samp class="rules-text">First</samp>`,
		"A new catalog entry would be created.", "No nearby listen: it would be recorded.", "Existing track:"} {
		require.Contains(t, body, want)
	}
	require.NotRegexp(t, `\b(UTC|GMT|BRT)\b|[+-]\d{2}:\d{2}`, body[strings.Index(body, `class="metadata-rules"`):strings.Index(body, "</main>")])
	require.False(t, rules()[0].Active)

	id, revision := strconv.FormatInt(rule.ID, 10), strconv.FormatInt(rule.Revision, 10)
	require.Equal(t, 303, post("active", "rule", id, "revision", revision, "active", "1").Code)
	require.True(t, rules()[0].Active)
	send("Second [Official Video]", stamp+100)
	track := func(title string) int {
		n, err := a.store.Count(`SELECT count(*) FROM listens l JOIN occurrences o ON o.id=l.track_id
			LEFT JOIN tracks_with_title t ON t.id=o.legacy_track_id WHERE l.profile_id=? AND coalesce(o.presented_title,t.title)=?`, p.ID, title)
		require.NoError(t, err)
		return n
	}
	require.Equal(t, 1, track("Second"))
	require.Equal(t, 1, track("First [Official Video]"), "history keeps its text")

	require.Equal(t, 303, post("save", suffixRule193(" (Live)")...).Code)
	second := rules()[1]
	require.Equal(t, 303, post("move", "rule", strconv.FormatInt(second.ID, 10), "direction", "up").Code)
	require.Equal(t, second.ID, rules()[0].ID)
	require.Equal(t, 303, post("move", "rule", strconv.FormatInt(second.ID, 10), "direction", "down").Code)
	require.Equal(t, second.ID, rules()[1].ID)

	// Editing turns the rule off; the page that showed the old revision can no longer turn it on.
	edit := append(suffixRule193(" [Video]"), "rule", id, "revision", revision)
	require.Equal(t, 303, post("save", edit...).Code)
	require.False(t, rules()[0].Active)
	stale := post("active", "rule", id, "revision", revision, "active", "1")
	require.Equal(t, 409, stale.Code)
	require.Contains(t, stale.Body.String(), "data changed")
	require.Contains(t, stale.Body.String(), `id="rules-list"`)
	require.False(t, rules()[0].Active)

	require.Equal(t, 400, post("delete", "rule", id).Code, "deletion needs the confirmation")
	require.Equal(t, 303, post("delete", "rule", id, "confirm", "1").Code)
	require.Len(t, rules(), 1)
	empty := taskRequest139(a, "GET", "/account/rules?preview=active", owner, nil, nil)
	require.Equal(t, 200, empty.Code)
	require.Contains(t, empty.Body.String(), "No recent listen matches these rules.")

	// Health offers the rules of the own profile only.
	health := taskRequest139(a, "GET", fmt.Sprintf("/admin/health?profile=%d", p.ID), owner, nil, nil)
	require.Contains(t, health.Body.String(), `href="/account/rules"`)
	visited := taskRequest139(a, "GET", fmt.Sprintf("/admin/health?profile=%d", p.ID), a.cookie, nil, nil)
	require.Equal(t, 200, visited.Code)
	require.NotContains(t, visited.Body.String(), `href="/account/rules"`)

	portuguese := taskRequest139(a, "GET", fmt.Sprintf("/account/rules?preview=%d", second.ID), owner, nil,
		map[string]string{"Accept-Language": "pt-BR"})
	for _, want := range []string{"Regras de metadados", "O catálogo é compartilhado", "Remover sufixo", "Nada é gravado", "Criar regra"} {
		require.Contains(t, portuguese.Body.String(), want)
	}
}

// TestMetadataRulesRefusedForms193 reports a refused form on the tab, keeps what was typed and stores
// nothing. The largest accepted texts fit the form limit.
func TestMetadataRulesRefusedForms193(t *testing.T) {
	a := taskApp139(t)
	owner, p := owner160(t, a)
	route := fmt.Sprintf("/admin/profile/%d/rules/", p.ID)
	post := func(action string, fields ...string) *httptest.ResponseRecorder {
		t.Helper()
		return taskRequest139(a, "POST", route+action, owner, rulesForm193(t, a, owner, p.Slug, fields...), nil)
	}
	count := func() int {
		rules, err := a.store.MetadataRules(t.Context(), p.ID)
		require.NoError(t, err)
		return len(rules)
	}
	for name, fields := range map[string][]string{
		"blank":       {"field", "title", "operation", "suffix", "pattern", "  ", "replacement", "", "origin", ""},
		"too long":    {"field", "title", "operation", "suffix", "pattern", strings.Repeat("a", 201), "replacement", "", "origin", ""},
		"field":       {"field", "mbid", "operation", "suffix", "pattern", "kept-text", "replacement", "", "origin", ""},
		"replacement": {"field", "title", "operation", "prefix", "pattern", "kept-text", "replacement", "x", "origin", ""},
		"unknown":     append(suffixRule193("kept-text"), "active", "1"),
		"bad id":      append(suffixRule193("kept-text"), "rule", "0", "revision", "1"),
	} {
		out := post("save", fields...)
		require.Equal(t, 400, out.Code, name)
		require.Contains(t, out.Body.String(), "Check the rule.", name)
		require.Contains(t, out.Body.String(), `id="rules-new"`, name)
		require.Zero(t, count(), name)
	}
	kept := post("save", "field", "release", "operation", "prefix", "pattern", "kept-text", "replacement", "x", "origin", "my player")
	for _, want := range []string{`value="kept-text"`, `value="x"`, `value="my player"`, `value="release" selected`, `value="prefix" selected`} {
		require.Contains(t, kept.Body.String(), want)
	}
	for _, action := range []string{"active", "move", "delete"} {
		require.Equal(t, 400, post(action, "rule", "x").Code, action)
	}
	wide := strings.Repeat("𝄞", 200)
	out := post("save", "field", "title", "operation", "replace", "pattern", wide, "replacement", strings.Repeat("𝄢", 200), "origin", wide)
	require.Equal(t, 303, out.Code, out.Body.String())
	for n := 1; n < ingest.MaxRules; n++ {
		_, err := a.store.SaveMetadataRule(t.Context(), p.ID, ingest.Rule{Field: ingest.FieldTitle, Operation: ingest.RemoveSuffix, Pattern: "x"})
		require.NoError(t, err)
	}
	full := taskRequest139(a, "GET", "/account/rules", owner, nil, nil).Body.String()
	require.Contains(t, full, "This profile already has the maximum number of rules.")
	require.NotContains(t, full, "Create rule")
	// A direct submission is refused too, with the same explanation.
	page := taskRequest139(a, "GET", "/account/keys", owner, nil, nil)
	form := url.Values{"csrf_token": {taskField139(t, page, "csrf_token")}, "submission_token": {taskField139(t, page, "submission_token")},
		"profile_slug": {p.Slug}}
	fields := suffixRule193("one more")
	for i := 0; i+1 < len(fields); i += 2 {
		form.Set(fields[i], fields[i+1])
	}
	out = taskRequest139(a, "POST", route+"save", owner, form, nil)
	require.Equal(t, 400, out.Code)
	// Once in the error message and once in place of the new rule form.
	require.Equal(t, 2, strings.Count(out.Body.String(), "This profile already has the maximum number of rules."))
	require.NotContains(t, out.Body.String(), "Check the rule.")
	require.Equal(t, ingest.MaxRules, count())
	for _, query := range []string{"preview=", "preview=x", "preview=-1", "preview=1&preview=2", "other=1"} {
		require.Equal(t, 400, taskRequest139(a, "GET", "/account/rules?"+query, owner, nil, nil).Code, query)
	}
	require.Equal(t, 404, taskRequest139(a, "GET", "/account/rules?preview=999999", owner, nil, nil).Code)
}

// TestMetadataRulesIsolation193 answers every other session, administrators included, with the same 404
// as a profile that does not exist, and changes nothing.
func TestMetadataRulesIsolation193(t *testing.T) {
	a := taskApp139(t)
	owner, p := owner160(t, a)
	other := ordinarySession161(t, a)
	rule, err := a.store.SaveMetadataRule(t.Context(), p.ID, ingest.Rule{Field: ingest.FieldTitle, Operation: ingest.RemoveSuffix,
		Pattern: "private-pattern"})
	require.NoError(t, err)
	require.NoError(t, a.store.SetMetadataRuleActive(t.Context(), p.ID, rule.ID, rule.Revision, true))
	rule.Active = true
	slug := func(cookie string) string {
		page := taskRequest139(a, "GET", "/account/profile", cookie, nil, nil)
		return taskField139(t, page, "slug")
	}
	id, revision := strconv.FormatInt(rule.ID, 10), strconv.FormatInt(rule.Revision, 10)
	actions := map[string][]string{
		"save":   append(suffixRule193("stolen"), "rule", id, "revision", revision),
		"active": {"rule", id, "revision", revision, "active", "0"},
		"move":   {"rule", id, "direction", "up"},
		"delete": {"rule", id, "confirm", "1"},
	}
	mainOf := func(body string) string {
		return regexp.MustCompile(`(?s)<main\b.*</main>`).FindString(body)
	}
	for name, cookie := range map[string]string{"ordinary": other, "root": a.cookie} {
		for action, fields := range actions {
			var answers []string
			for _, target := range []int32{p.ID, 999999} {
				form := rulesForm193(t, a, cookie, p.Slug, fields...)
				out := taskRequest139(a, "POST", fmt.Sprintf("/admin/profile/%d/rules/%s", target, action), cookie, form, nil)
				require.Equal(t, 404, out.Code, "%s %s %d", name, action, target)
				require.NotContains(t, out.Body.String(), "private-pattern")
				answers = append(answers, mainOf(out.Body.String()))
			}
			require.Equal(t, answers[1], answers[0], name+" "+action)
			// Their own profile does not reach a foreign rule either.
			own := slug(cookie)
			profile, err := a.store.GetListeningProfile(t.Context(), own)
			require.NoError(t, err)
			form := rulesForm193(t, a, cookie, own, fields...)
			out := taskRequest139(a, "POST", fmt.Sprintf("/admin/profile/%d/rules/%s", profile.ID, action), cookie, form, nil)
			require.Equal(t, 404, out.Code, "%s %s own", name, action)
		}
		require.Equal(t, 404, taskRequest139(a, "GET", "/account/rules?preview="+id, cookie, nil, nil).Code, name)
		for _, path := range []string{"/account/rules", "/account/rules?preview=active"} {
			require.NotContains(t, taskRequest139(a, "GET", path, cookie, nil, nil).Body.String(), "private-pattern", name)
		}
		rules, err := a.store.MetadataRules(t.Context(), p.ID)
		require.NoError(t, err)
		require.Equal(t, []ingest.Rule{rule}, rules, name)
	}
	// The administration context of another account shows no rules tab or section.
	context := taskRequest139(a, "GET", fmt.Sprintf("/admin?profile=%d", p.ID), a.cookie, nil, nil).Body.String()
	require.NotContains(t, context, "/account/rules\"")
	require.Equal(t, 400, taskRequest139(a, "GET", fmt.Sprintf("/admin?section=rules&profile=%d", p.ID), a.cookie, nil, nil).Code)

	// Without a session, a token or the right method nothing changes.
	route := fmt.Sprintf("/admin/profile/%d/rules/delete", p.ID)
	form := rulesForm193(t, a, owner, p.Slug, actions["delete"]...)
	require.GreaterOrEqual(t, taskRequest139(a, "POST", route, "", form, nil).Code, 401)
	require.Equal(t, 404, taskRequest139(a, "POST", route, other, form, nil).Code, "authorization precedes the form")
	foreign := rulesForm193(t, a, other, p.Slug, actions["delete"]...)
	require.Equal(t, 403, taskRequest139(a, "POST", route, owner, foreign, nil).Code, "another session's token")
	form.Del("csrf_token")
	require.Equal(t, 403, taskRequest139(a, "POST", route, owner, form, nil).Code)
	form = rulesForm193(t, a, owner, p.Slug, actions["delete"]...)
	require.Equal(t, 403, taskRequest139(a, "POST", route, owner, form, map[string]string{"Origin": "https://evil.test"}).Code)
	require.Equal(t, 404, taskRequest139(a, "GET", route, owner, nil, nil).Code)
	visitor := taskRequest139(a, "GET", "/account/rules", "", nil, nil)
	require.Contains(t, visitor.Body.String(), `name="password"`)
	require.NotContains(t, visitor.Body.String(), "private-pattern")
	rules, err := a.store.MetadataRules(t.Context(), p.ID)
	require.NoError(t, err)
	require.Equal(t, []ingest.Rule{rule}, rules)
}

// TestMetadataRuleService193 enforces ownership below the HTTP layer, with a live session.
func TestMetadataRuleService193(t *testing.T) {
	a := taskApp139(t)
	ownerCookie, p := owner160(t, a)
	user := func(cookie string) *models.User {
		identity, err := admin.Authenticate(t.Context(), a.store, uuidOf193(t, cookie))
		require.NoError(t, err)
		return identity.User
	}
	owner := user(ownerCookie)
	rule := ingest.Rule{Field: ingest.FieldTitle, Operation: ingest.RemoveSuffix, Pattern: "x"}
	saved, err := admin.SaveMetadataRule(t.Context(), a.store, owner, p.ID, rule)
	require.NoError(t, err)
	for name, actor := range map[string]*models.User{"ordinary": user(ordinarySession161(t, a)), "root": user(a.cookie)} {
		_, _, err := admin.MetadataRules(t.Context(), a.store, actor, p.ID)
		require.ErrorIs(t, err, db.ErrNotFound, name)
		_, err = admin.SaveMetadataRule(t.Context(), a.store, actor, p.ID, rule)
		require.ErrorIs(t, err, db.ErrNotFound, name)
		require.ErrorIs(t, admin.SetMetadataRuleActive(t.Context(), a.store, actor, p.ID, saved.ID, saved.Revision, true), db.ErrNotFound, name)
		require.ErrorIs(t, admin.MoveMetadataRule(t.Context(), a.store, actor, p.ID, saved.ID, true), db.ErrNotFound, name)
		require.ErrorIs(t, admin.DeleteMetadataRule(t.Context(), a.store, actor, p.ID, saved.ID), db.ErrNotFound, name)
		_, err = admin.PreviewMetadataRules(t.Context(), a.store, actor, p.ID, 0)
		require.ErrorIs(t, err, db.ErrNotFound, name)
	}
	_, _, err = admin.MetadataRules(t.Context(), a.store, nil, p.ID)
	require.ErrorIs(t, err, admin.ErrUnauthorized)
	// A user object without a live session, such as an ingestion identity, cannot manage rules.
	stale := *owner
	require.NoError(t, a.store.DeleteSession(t.Context(), owner.SessionID))
	_, _, err = admin.MetadataRules(t.Context(), a.store, &stale, p.ID)
	require.ErrorIs(t, err, admin.ErrUnauthorized)
	rules, err := a.store.MetadataRules(t.Context(), p.ID)
	require.NoError(t, err)
	require.Equal(t, []ingest.Rule{saved}, rules)
}

// uuidOf193 reads the session ID carried by a test cookie.
func uuidOf193(t *testing.T, cookie string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(cookie)
	require.NoError(t, err)
	return id
}
