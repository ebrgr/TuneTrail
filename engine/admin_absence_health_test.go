package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/enrichment"
	"github.com/stretchr/testify/require"
)

// absenceEngineSource stands in for a running enrichment provider in the engine tests.
type absenceEngineSource struct {
	instance string
}

func (p absenceEngineSource) Lookup(context.Context, enrichment.Request) enrichment.Result {
	return enrichment.Result{Status: enrichment.Absent}
}

func (p absenceEngineSource) Instance() string { return p.instance }

// TestAbsenceHealthPageListsAndReconsults exercises the real routes with production descriptors:
// the listing is profile-scoped, the reconsult action uses the session CSRF, and both languages
// render the section.
func TestAbsenceHealthPageListsAndReconsults(t *testing.T) {
	a := newProfileTestApp(t)
	registry := enrichment.NewRegistry()
	require.NoError(t, registry.Register(enrichment.SubsonicDescriptor, absenceEngineSource{"subsonic-instance"}))
	require.NoError(t, registry.Register(enrichment.MusicBrainzDescriptor, absenceEngineSource{"musicbrainz-instance"}))
	require.NoError(t, a.store.ConfigureEnrichmentProviders(t.Context(), registry))

	seedAbsenceEngineTrack := func(profile, occurrence int32, title string, withValue bool) {
		require.NoError(t, a.store.Exec(`INSERT INTO recordings(id) VALUES(?)`, occurrence))
		require.NoError(t, a.store.Exec(`INSERT INTO occurrences(id,recording_id,presented_title) VALUES(?,?,?)`, occurrence, occurrence, title))
		require.NoError(t, a.store.Exec(`INSERT INTO artists(id) VALUES(?)`, occurrence+100))
		require.NoError(t, a.store.Exec(`INSERT INTO artist_aliases VALUES(?1,?2,'fixture',1)`, occurrence+100, title+" artist"))
		require.NoError(t, a.store.Exec(`INSERT INTO occurrence_credits(occurrence_id,position,name,artist_id) VALUES(?1,0,?2,?3)`, occurrence, title+" artist", occurrence+100))
		require.NoError(t, a.store.Exec(`INSERT INTO listens(profile_id,track_id,listened_at,event_id,origin)
			VALUES(?1,?2,1700000000+?2,'event:'||?2,'listenbrainz_api')`, profile, occurrence))
		require.NoError(t, a.store.Exec(`INSERT INTO metadata_sources(source,instance) VALUES('navidrome-subsonic','subsonic-instance') ON CONFLICT(source,instance) DO NOTHING`))
		require.NoError(t, a.store.Exec(`INSERT INTO metadata_sources(source,instance) VALUES('musicbrainz-search','musicbrainz-instance') ON CONFLICT(source,instance) DO NOTHING`))
		require.NoError(t, a.store.Exec(`INSERT INTO enrichment_absences(profile_id,source_id,occurrence_id,partial)
			SELECT ?1,id,?2,0 FROM metadata_sources WHERE source='navidrome-subsonic' AND instance='subsonic-instance'`, profile, occurrence))
		require.NoError(t, a.store.Exec(`INSERT INTO enrichment_absences(profile_id,source_id,occurrence_id,partial)
			SELECT ?1,id,?2,0 FROM metadata_sources WHERE source='musicbrainz-search' AND instance='musicbrainz-instance'`, profile, occurrence))
		if withValue {
			require.NoError(t, a.store.Exec(`INSERT INTO descriptive_metadata(profile_id,occurrence_id,source_id,kind,value,observed_at)
				SELECT ?1,?2,id,'genre','Rock','2026-01-01T00:00:00Z' FROM metadata_sources WHERE source='musicbrainz-search' AND instance='musicbrainz-instance'`, profile, occurrence))
		}
	}
	seedAbsenceEngineTrack(1, 101, "Engine one", false)
	seedAbsenceEngineTrack(1, 102, "Engine valued", true)
	seedAbsenceEngineTrack(2, 201, "Engine two", false)
	// One accepted receipt links the profile-1 track so the reconsult can queue it.
	require.NoError(t, a.store.Exec(`UPDATE relay_delivery_gate SET policy='durable'`))
	require.NoError(t, a.store.Exec(`INSERT INTO integrations(id,profile_id,source_type,created_at) VALUES('engine:source',1,'listenbrainz',0)`))
	require.NoError(t, a.store.Exec(`INSERT INTO ingest_events(receipt_id,profile_id,source_instance_id,schema_version,
		source_type,adapter_version,batch_id,item_ordinal,operation,received_at,time_precision,time_semantics,original_snapshot,
		snapshot_digest,digest_version,mode,state,event_id,duplicate_decision,reason_codes,rule_version,evidence,resolved_at,
		delivery_policy,identity_status,occurrence_id,recording_id,resolver_variant)
		SELECT 'engine:101',1,'engine:source',1,'listenbrainz','1','fixture',0,'single',1700000000,
		'second','start',json_object('title','Engine one'),'fixture','1','active','accepted',event_id,'different',
		json_array('fixture'),'fixture-rule','{}',1700000001,'durable','resolved',track_id,recording_id,'occurrence'
		FROM listens l JOIN occurrences o ON o.id=l.track_id WHERE l.profile_id=1 AND l.track_id=101`))

	ownerSession, err := a.store.SaveSession(t.Context(), 2, time.Now().Add(time.Hour), false)
	require.NoError(t, err)
	require.NoError(t, a.store.Exec(`UPDATE users SET status='active',password=(SELECT password FROM users WHERE id=1) WHERE id=2`))
	owner := *a
	owner.cookie = ownerSession.ID.String()

	const health = "/admin/health"
	rootPage := a.request(http.MethodGet, health+"?profile=1", "", "", true)
	require.Equal(t, http.StatusOK, rootPage.Code, rootPage.Body.String())
	body := rootPage.Body.String()
	require.Contains(t, body, "No metadata answers: 1")
	require.Contains(t, body, "Engine one")
	require.Contains(t, body, "No data from Navidrome")
	require.Contains(t, body, "No data from MusicBrainz")
	require.NotContains(t, body, "Engine valued", "a recorded value keeps the item out")
	require.NotContains(t, body, "Engine two", "another profile's items stay out")
	require.Contains(t, body, `name="absence-track-101"`)

	ownerPage := owner.request(http.MethodGet, health+"?profile=2", "", "", true)
	require.Equal(t, http.StatusOK, ownerPage.Code)
	require.Contains(t, ownerPage.Body.String(), "Engine two")
	require.NotContains(t, ownerPage.Body.String(), "Engine one")

	// The same section renders in Portuguese with the same structure.
	ptRequest := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.AddCookie(&http.Cookie{Name: "tunetrail_language", Value: "pt-BR"})
		r.AddCookie(&http.Cookie{Name: "tunetrail_session", Value: a.cookie})
		w := httptest.NewRecorder()
		a.router.ServeHTTP(w, r)
		return w
	}
	ptPage := ptRequest(health + "?profile=1")
	require.Equal(t, http.StatusOK, ptPage.Code)
	require.Contains(t, ptPage.Body.String(), "Respostas sem metadado: 1")
	require.Contains(t, ptPage.Body.String(), "Sem dado do Navidrome")
	require.Contains(t, ptPage.Body.String(), "Sem dado do MusicBrainz")
	require.Contains(t, ptPage.Body.String(), "Reconsultar selecionados")

	csrf := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`)
	token := csrf.FindStringSubmatch(body)
	require.Len(t, token, 2)
	form := url.Values{"csrf_token": {token[1]}, "absence-track-101": {"1"}, "absence-track-102": {"1"}}
	r := httptest.NewRequest(http.MethodPost, "/admin/health/reconsult?profile=1", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: "tunetrail_session", Value: a.cookie})
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, r)
	require.Equal(t, http.StatusSeeOther, w.Code, w.Body.String())
	count, err := a.store.Count(`SELECT count(*) FROM enrichment_absences WHERE profile_id=1 AND occurrence_id IN (101,102)`)
	require.NoError(t, err)
	require.Equal(t, 0, count, "the chosen marks are gone")
	jobs, err := a.store.Count(`SELECT count(*) FROM enrichment_jobs WHERE receipt_id='engine:101' AND state='pending'`)
	require.NoError(t, err)
	require.Equal(t, 1, jobs, "one listen of the chosen entity is queued")

	// A cross-profile reconsult is refused and touches nothing.
	form = url.Values{"csrf_token": {token[1]}, "absence-track-201": {"1"}}
	r = httptest.NewRequest(http.MethodPost, "/admin/health/reconsult?profile=1", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: "tunetrail_session", Value: a.cookie})
	w = httptest.NewRecorder()
	a.router.ServeHTTP(w, r)
	require.Equal(t, http.StatusSeeOther, w.Code)
	other, err := a.store.Count(`SELECT count(*) FROM enrichment_absences WHERE profile_id=2 AND occurrence_id=201`)
	require.NoError(t, err)
	require.Equal(t, 2, other, "profile 2 marks stay intact")

	// The batch limit rejects oversized submissions before any change.
	oversized := url.Values{"csrf_token": {token[1]}}
	for i := 1; i <= 26; i++ {
		oversized.Set(fmt.Sprintf("absence-track-%d", i), "1")
	}
	r = httptest.NewRequest(http.MethodPost, "/admin/health/reconsult?profile=1", strings.NewReader(oversized.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: "tunetrail_session", Value: a.cookie})
	w = httptest.NewRecorder()
	a.router.ServeHTTP(w, r)
	require.Equal(t, http.StatusBadRequest, w.Code)
}
