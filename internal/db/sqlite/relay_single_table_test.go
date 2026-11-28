package sqlite

import (
	"database/sql"
	"fmt"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/enrichment"
	"github.com/ebrgr/TuneTrail/internal/ingest"
	"github.com/ebrgr/TuneTrail/internal/mbz"
	"github.com/ebrgr/TuneTrail/internal/relay"
	"github.com/ebrgr/TuneTrail/internal/testfixtures"
	"github.com/stretchr/testify/require"
)

// saveRelayBefore30 runs the statements SetProfileRelay used up to schema 29, where triggers on
// profile_relays kept the queue state. Historical fixtures and the equivalence tests rely on it.
func saveRelayBefore30(t *testing.T, s *Sqlite, profile int, url, token string) error {
	t.Helper()
	if url == "" && token == "" {
		_, err := s.db.Exec(`DELETE FROM profile_relays WHERE profile_id=?`, profile)
		return err
	}
	if canonical, _, err := canonicalRelay(url); err == nil {
		url = canonical
	}
	_, err := s.db.Exec(`INSERT INTO profile_relays(profile_id,url,token) VALUES(?,?,?)
		ON CONFLICT(profile_id) DO UPDATE SET url=excluded.url,token=excluded.token`, profile, url, token)
	return err
}

// The two layouts of one profile's relay: endpoint, token and every queue state column.
const (
	relayState29 = `SELECT d.generation,d.config_version,d.open_count,d.paused_until,d.pause_class,d.backoff_count,
		d.lease_owner,d.lease_until,d.work_version,d.last_claim_at,d.awaiting_approval,r.url,r.token
		FROM relay_destinations d LEFT JOIN profile_relays r USING(profile_id) WHERE d.profile_id=?`
	relayState30 = `SELECT generation,config_version,open_count,paused_until,pause_class,backoff_count,
		lease_owner,lease_until,work_version,last_claim_at,awaiting_approval,url,token
		FROM relay_destinations WHERE profile_id=?`
)

// relayState renders a profile's relay. A retry deadline set from the clock is reduced to "soon".
func relayState(t *testing.T, s *Sqlite, query string, profile int) string {
	t.Helper()
	values, pointers := make([]any, 13), make([]any, 13)
	for i := range values {
		pointers[i] = &values[i]
	}
	err := s.db.QueryRow(query, profile).Scan(pointers...)
	if err == sql.ErrNoRows {
		return "no destination"
	}
	require.NoError(t, err)
	if until, ok := values[3].(int64); ok && until > time.Now().Unix()-60 {
		values[3] = "soon"
	}
	return fmt.Sprintf("gen=%v config=%v open=%v until=%v pause=%v backoff=%v lease=%v/%v work=%v claim=%v draft=%v url=%v token=%v", values...)
}

// relayWriter is one side of the equivalence tests: a store and the way its schema saves a relay.
type relayWriter struct {
	store *Sqlite
	state string
	save  func(t *testing.T, profile int, url, token string) error
}

// relayWriters pairs the schema 29 triggers with the current single statement writers.
func relayWriters(t *testing.T) (before, after relayWriter) {
	t.Helper()
	old, _, _ := migrationDB(t, 29)
	current, _, _ := migrationDB(t, currentSchemaVersion)
	before = relayWriter{store: old, state: relayState29, save: func(t *testing.T, profile int, url, token string) error {
		return saveRelayBefore30(t, old, profile, url, token)
	}}
	after = relayWriter{store: current, state: relayState30, save: func(t *testing.T, profile int, url, token string) error {
		return current.SetProfileRelay(t.Context(), int32(profile), url, token)
	}}
	return before, after
}

// dirtyRelayState gives every state column a distinct value, so a change or a missing reset shows.
const dirtyRelayState = `UPDATE relay_destinations SET open_count=7,paused_until=999,pause_class='server',backoff_count=3,
	lease_owner='worker',lease_until=888,work_version=5,last_claim_at=6,generation=generation+3,config_version=config_version+4
	WHERE profile_id=?`

// TestRelaySingleTableTransitions compares every save and removal, from every kind of starting state,
// with what the schema 29 triggers did.
func TestRelaySingleTableTransitions(t *testing.T) {
	const url, token = "https://relay.test/a", "fictional-one"
	configure := func(t *testing.T, w relayWriter, profile int, url, token string, approved bool) {
		require.NoError(t, w.save(t, profile, url, token))
		execSQL(t, w.store, dirtyRelayState, profile)
		if approved {
			execSQL(t, w.store, `UPDATE relay_destinations SET awaiting_approval=0 WHERE profile_id=?`, profile)
		}
	}
	permission := func(t *testing.T, w relayWriter, profile int) {
		require.NoError(t, w.store.SetRelayPermission(t.Context(), int32(profile),
			RelayPermission{HostPort: "relay.test:443", Prefix: netip.MustParsePrefix("10.0.0.1/32"), Private: true}))
	}
	starts := []struct {
		name  string
		setup func(t *testing.T, w relayWriter, profile int)
	}{
		{"never configured", func(*testing.T, relayWriter, int) {}},
		{"only a permission", permission},
		{"only a permission, paused", func(t *testing.T, w relayWriter, profile int) {
			permission(t, w, profile)
			execSQL(t, w.store, dirtyRelayState, profile)
		}},
		{"removed", func(t *testing.T, w relayWriter, profile int) {
			configure(t, w, profile, url, token, true)
			require.NoError(t, w.save(t, profile, "", ""))
		}},
		{"removed draft, paused", func(t *testing.T, w relayWriter, profile int) {
			configure(t, w, profile, url, token, false)
			require.NoError(t, w.save(t, profile, "", ""))
			execSQL(t, w.store, `UPDATE relay_destinations SET pause_class='auth',backoff_count=2,open_count=1 WHERE profile_id=?`, profile)
		}},
		{"draft", func(t *testing.T, w relayWriter, profile int) { configure(t, w, profile, url, token, false) }},
		{"approved", func(t *testing.T, w relayWriter, profile int) { configure(t, w, profile, url, token, true) }},
		// A blocked endpoint kept by the schema 12 upgrade stays as typed, not canonical.
		{"approved, stored as typed", func(t *testing.T, w relayWriter, profile int) {
			configure(t, w, profile, url, token, true)
			table := "relay_destinations"
			if w.state == relayState29 {
				table = "profile_relays"
			}
			execSQL(t, w.store, `UPDATE `+table+` SET url='HTTPS://RELAY.test.:443/a' WHERE profile_id=?`, profile)
		}},
		{"approved, empty token", func(t *testing.T, w relayWriter, profile int) { configure(t, w, profile, url, "", true) }},
		{"approved, empty endpoint", func(t *testing.T, w relayWriter, profile int) { configure(t, w, profile, "", token, true) }},
		{"approved, unreadable endpoint", func(t *testing.T, w relayWriter, profile int) { configure(t, w, profile, "not a url", token, true) }},
	}
	operations := []struct{ name, url, token string }{
		{"same", url, token},
		{"other spelling", "HTTPS://RELAY.TEST.:443/a/", token},
		{"new endpoint", "https://relay.test/b", token},
		{"new token", url, "fictional-two"},
		{"new endpoint and token", "https://else.test", "fictional-two"},
		{"empty token", url, ""},
		{"empty endpoint", "", token},
		{"unreadable endpoint", "not a url", token},
		{"remove", "", ""},
	}
	before, after := relayWriters(t)
	profile := 0
	for _, start := range starts {
		for _, operation := range operations {
			profile++
			name := start.name + ", " + operation.name
			states := map[string][]string{}
			for side, w := range map[string]relayWriter{"before": before, "after": after} {
				testfixtures.Profile(t, w.store, profile, fmt.Sprintf("p%d", profile), "Profile", 0)
				start.setup(t, w, profile)
				states[side] = append(states[side], relayState(t, w.store, w.state, profile))
				require.NoError(t, w.save(t, profile, operation.url, operation.token), name)
				states[side] = append(states[side], relayState(t, w.store, w.state, profile))
				// A second save of the same values must settle in the same place on both sides.
				require.NoError(t, w.save(t, profile, operation.url, operation.token), name)
				states[side] = append(states[side], relayState(t, w.store, w.state, profile))
			}
			require.Equal(t, states["before"], states["after"], name)
		}
	}
	// A relay cannot be saved for a profile that does not exist, and removing one is harmless.
	require.Error(t, after.store.SetProfileRelay(t.Context(), 9999, url, token))
	require.NoError(t, after.store.SetProfileRelay(t.Context(), 9999, "", ""))
}

// TestRelaySingleTableFirstSave states the transitions in absolute terms.
func TestRelaySingleTableFirstSave(t *testing.T) {
	s, _, _ := migrationDB(t, currentSchemaVersion)
	testfixtures.Profile(t, s, 1, "one", "One", 0)
	require.NoError(t, s.SetProfileRelay(t.Context(), 1, "https://relay.test/a", "fictional"))
	require.Equal(t, "gen=1 config=2 open=0 until=<nil> pause=<nil> backoff=0 lease=<nil>/<nil> work=0 claim=0 draft=1 url=https://relay.test/a token=fictional",
		relayState(t, s, relayState30, 1))
	execSQL(t, s, dirtyRelayState, 1)
	execSQL(t, s, `UPDATE relay_destinations SET awaiting_approval=0`)
	require.NoError(t, s.SetProfileRelay(t.Context(), 1, "https://relay.test/b", "fictional"))
	require.Equal(t, "gen=5 config=7 open=0 until=<nil> pause=<nil> backoff=0 lease=worker/888 work=5 claim=6 draft=1 url=https://relay.test/b token=fictional",
		relayState(t, s, relayState30, 1))
	require.NoError(t, s.SetProfileRelay(t.Context(), 1, "", ""))
	require.Equal(t, "gen=6 config=8 open=0 until=<nil> pause=<nil> backoff=0 lease=worker/888 work=5 claim=6 draft=1 url=<nil> token=<nil>",
		relayState(t, s, relayState30, 1))
}

// TestRelaySingleTableLegacyBootstrap compares the environment bootstrap with the schema 29 insert.
func TestRelaySingleTableLegacyBootstrap(t *testing.T) {
	for _, endpoint := range []string{"https://8.8.8.8/prefix", "http://127.0.0.1:80/prefix", "https://offline.test"} {
		for _, start := range []string{"never configured", "only a permission", "removed", "approved"} {
			t.Run(start+" "+endpoint, func(t *testing.T) {
				before, after := relayWriters(t)
				states := map[string]string{}
				for side, w := range map[string]relayWriter{"before": before, "after": after} {
					testfixtures.Profile(t, w.store, 1, "one", "One", 0)
					execSQL(t, w.store, "UPDATE users SET role='admin',status='active',password=X'01' WHERE id=1")
					if start != "never configured" {
						require.NoError(t, w.store.SetRelayPermission(t.Context(), 1, RelayPermission{HostPort: "relay.test:80", HTTP: true}))
						execSQL(t, w.store, dirtyRelayState, 1)
					}
					if start == "removed" || start == "approved" {
						require.NoError(t, w.save(t, 1, "https://relay.test", "kept"))
						execSQL(t, w.store, `UPDATE relay_destinations SET awaiting_approval=0,pause_class='auth'`)
					}
					if start == "removed" {
						require.NoError(t, w.save(t, 1, "", ""))
					}
					if side == "after" {
						require.NoError(t, w.store.initializeLegacyRelay(t.Context(), endpoint, "legacy", lookupFixture{}))
					} else if start != "approved" {
						// What initializeLegacyRelay ran up to schema 29: insert if absent, then seed.
						canonical, _, err := canonicalRelay(endpoint)
						require.NoError(t, err)
						execSQL(t, w.store, `INSERT INTO profile_relays(profile_id,url,token) VALUES (1,?,'legacy') ON CONFLICT(profile_id) DO NOTHING`, canonical)
						seeds := []relaySeed{{raw: endpoint, admin: true, blocked: true}}
						resolveRelaySeeds(t.Context(), seeds, lookupFixture{})
						seeds[0].profile = 1
						tx, err := w.store.db.Begin()
						require.NoError(t, err)
						require.NoError(t, applyRelaySeed(t.Context(), tx, seeds[0]))
						require.NoError(t, tx.Commit())
					}
					states[side] = relayState(t, w.store, w.state, 1)
				}
				require.Equal(t, states["before"], states["after"])
				require.Equal(t, 1, scalar(t, after.store, `SELECT count(*) FROM legacy_relay_binding WHERE profile_id=1`))
				want := "legacy"
				if start == "approved" {
					want = "kept"
				}
				require.Equal(t, 1, scalar(t, after.store, `SELECT count(*) FROM relay_destinations WHERE token=? AND awaiting_approval=?`,
					want, want == "legacy"))
			})
		}
	}
}

// TestRelaySingleTableReaders treats a queue state without a configuration as no relay at all.
func TestRelaySingleTableReaders(t *testing.T) {
	s, _, _ := migrationDB(t, currentSchemaVersion)
	ctx := t.Context()
	testfixtures.Profile(t, s, 1, "one", "One", 0)
	testfixtures.Profile(t, s, 2, "two", "Two", 0)
	execSQL(t, s, "UPDATE users SET role='admin',status='active',password=X'01' WHERE id=1")
	require.NoError(t, s.SetRelayPermission(ctx, 1, RelayPermission{HostPort: "relay.test:80", HTTP: true}))
	require.NoError(t, s.SetProfileRelay(ctx, 2, "https://relay.test", "fictional"))
	require.NoError(t, s.SetProfileRelay(ctx, 2, "", ""))
	require.Equal(t, 1, scalar(t, s, `SELECT awaiting_approval FROM relay_destinations WHERE profile_id=2`))
	root, err := s.SaveSession(ctx, 1, time.Now().Add(time.Hour), false)
	require.NoError(t, err)
	for _, profile := range []int32{1, 2, 3} {
		url, token, err := s.GetProfileRelay(ctx, profile)
		require.NoError(t, err)
		require.Empty(t, url+token)
		draft, err := s.RelayAwaitingApproval(ctx, profile)
		require.NoError(t, err)
		require.False(t, draft)
		_, _, err = s.relayGrantEndpoint(ctx, profile)
		require.ErrorIs(t, err, db.ErrNotFound)
		_, err = s.RelayGrant(ctx, root.ID, profile)
		require.ErrorIs(t, err, db.ErrNotFound)
		approved, err := s.RelayTestApproved(ctx, profile, "", "")
		require.NoError(t, err)
		require.False(t, approved)
	}
	// A claim that matches the fences of a profile without a relay finds no target.
	execSQL(t, s, `UPDATE relay_destinations SET lease_owner='owner',lease_until=1 WHERE profile_id=1`)
	batch := relay.Batch{Profile: 1, Generation: 1, ConfigVersion: int64(scalar(t, s, `SELECT config_version FROM relay_destinations WHERE profile_id=1`)), Owner: "owner"}
	_, _, _, err = s.RelayTarget(ctx, batch)
	require.ErrorIs(t, err, sql.ErrNoRows)
	panel, err := s.RelayPolicyProfiles(ctx, root.ID, 0)
	require.NoError(t, err)
	require.Len(t, panel, 2)
	for _, profile := range panel {
		require.False(t, profile.Configured)
	}
	require.ErrorContains(t, s.initializeLegacyRelay(ctx, "https://offline.test", "fixture", lookupFixture{}), "not associated")
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM relay_destinations WHERE url IS NOT NULL`),
		"two profiles never receive the environment relay")
	// A saved relay shows as configured, and only its approval makes the exact credential testable.
	require.NoError(t, s.SetProfileRelay(ctx, 2, "https://relay.test", "fictional"))
	panel, err = s.RelayPolicyProfiles(ctx, root.ID, 2)
	require.NoError(t, err)
	require.Len(t, panel, 1)
	require.True(t, panel[0].Configured)
	require.True(t, panel[0].Draft)
	for _, approval := range []int{0, 1} {
		execSQL(t, s, `UPDATE relay_destinations SET awaiting_approval=? WHERE profile_id=2`, 1-approval)
		for token, matches := range map[string]bool{"fictional": approval == 1, "another": false} {
			approved, err := s.RelayTestApproved(ctx, 2, "https://relay.test", token)
			require.NoError(t, err)
			require.Equal(t, matches, approved, "%d %s", approval, token)
		}
	}
}

// TestRelaySingleTableEmptyToken keeps the empty token condition of every delivery query on its own:
// the token is cleared in place, so the generation and the approval still match.
func TestRelaySingleTableEmptyToken(t *testing.T) {
	s, _ := relayStoreFixture(t)
	ctx := t.Context()
	now := time.Now().Add(time.Minute).UTC()
	setToken := func(token string) {
		execSQL(t, s, `UPDATE relay_destinations SET token=? WHERE profile_id=1`, token)
	}
	// Admission captures no generation without a token.
	setToken("")
	relayReceipt(t, s, 1, "no-token", now)
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM ingest_events WHERE receipt_id='no-token' AND relay_admission_generation IS NULL`))
	resolveOccurrenceFixture(t, s, nil)
	// A receipt admitted with a token queues nothing if the token is gone when it resolves.
	setToken("relay-fixture")
	relayReceipt(t, s, 1, "cleared", now.Add(time.Hour))
	setToken("")
	resolveOccurrenceFixture(t, s, nil)
	requireReceiptState(t, s, "cleared", "accepted")
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM outbox`))
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM integrations WHERE id='relay:1'`))
	// Queued work is neither claimed nor retried without a token.
	setToken("relay-fixture")
	relayReceipt(t, s, 1, "queued", now.Add(2*time.Hour))
	resolveOccurrenceFixture(t, s, nil)
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM outbox WHERE state='pending'`))
	setToken("")
	batch, err := s.ClaimRelayBatch(ctx, now)
	require.NoError(t, err)
	require.Empty(t, batch.Items)
	var item string
	require.NoError(t, s.db.QueryRow(`SELECT id FROM outbox`).Scan(&item))
	execSQL(t, s, `UPDATE outbox SET state='failed',next_attempt_at=NULL`)
	retried, err := s.RetryRelayItem(ctx, 1, item, now)
	require.NoError(t, err)
	require.False(t, retried)
	setToken("relay-fixture")
	retried, err = s.RetryRelayItem(ctx, 1, item, now)
	require.NoError(t, err)
	require.True(t, retried)
	batch, err = s.ClaimRelayBatch(ctx, now)
	require.NoError(t, err)
	require.Len(t, batch.Items, 1)
}

// TestRelaySingleTableEnrichmentConditions queues the profile relay source only for an approved
// credential, even when the captured generation still matches.
func TestRelaySingleTableEnrichmentConditions(t *testing.T) {
	for change, jobs := range map[string]int{
		`token=token`: 1, `awaiting_approval=1`: 0, `token=''`: 0,
	} {
		t.Run(change, func(t *testing.T) {
			s := configuredEnrichmentFixture(t)
			require.NoError(t, s.ConfigureEnrichment(t.Context(), false))
			approveListenBrainz175(t, s, 1, enrichment.ListenBrainzBase, "profile-one")
			id := admitOccurrenceFixture(t, s, ingest.Snapshot{Title: "Title", Artist: "Artist", Release: "Album"}, 1700000751, "conditions")
			execSQL(t, s, `UPDATE relay_destinations SET `+change+` WHERE profile_id=1`)
			resolveOccurrenceFixture(t, s, &mbz.MbzErrorCaller{})
			requireReceiptState(t, s, id, "accepted")
			require.Equal(t, jobs, scalar(t, s, `SELECT count(*) FROM enrichment_jobs WHERE receipt_id=?`, id))
		})
	}
}

// TestRelaySingleTableSchema keeps one relay table and none of the synchronization triggers.
func TestRelaySingleTableSchema(t *testing.T) {
	s, _, _ := migrationDB(t, currentSchemaVersion)
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM sqlite_schema WHERE name IN ('profile_relays','trg_relay_destination_insert',
		'trg_relay_destination_update','trg_relay_destination_delete','trg_relay_draft_insert','trg_relay_draft_change')
		OR sql LIKE '%profile_relays%' OR tbl_name='relay_destinations' AND type='trigger'`))
	require.Equal(t, []string{"profile_id", "generation", "config_version", "open_count", "paused_until", "pause_class",
		"backoff_count", "lease_owner", "lease_until", "work_version", "last_claim_at", "awaiting_approval", "url", "token"},
		tableColumns(t, s, "relay_destinations"))
	testfixtures.Profile(t, s, 1, "one", "One", 0)
	for _, columns := range []string{"url) VALUES(1,'https://relay.test'", "token) VALUES(1,'fictional'"} {
		_, err := s.db.Exec(`INSERT INTO relay_destinations(profile_id,` + columns + `)`)
		require.ErrorContains(t, err, "CHECK constraint failed", columns)
	}
	require.NoError(t, checkDatabase(s.db))
	execSQL(t, s, `CREATE TABLE profile_relays(profile_id INTEGER)`)
	require.ErrorContains(t, checkDatabase(s.db), "unexpected table profile_relays")
}

// The five triggers that only synchronized the two relay tables.
var relaySyncTriggers = []string{"trg_relay_destination_delete", "trg_relay_destination_insert", "trg_relay_destination_update",
	"trg_relay_draft_change", "trg_relay_draft_insert"}

// seedRelayQueue configures, on schema 29, every kind of relay state with queued work.
// Profile 1 is approved with an open item; 2 is a paused draft; 3 was removed; 4 holds only a permission.
func seedRelayQueue(t *testing.T, s *Sqlite) {
	t.Helper()
	for id := 3; id <= 4; id++ {
		testfixtures.Profile(t, s, id, fmt.Sprintf("relay%d", id), "Relay", 0)
	}
	// Queued work needs accepted receipts. They are resolved while no relay exists, because the current
	// resolver reads the relay only for receipts admitted under one.
	execSQL(t, s, `DELETE FROM profile_relays`)
	if scalar(t, s, `SELECT count(*) FROM ingest_events WHERE profile_id=1 AND state='accepted'`) < 2 {
		// Schema 29 keeps the review setting in its own table, while the current resolver reads the profile
		// column (ISSUE-206). The column exists only while the fixture resolves; the upgrade validates the layout.
		execSQL(t, s, `INSERT INTO profile_ingest_review(profile_id,review) VALUES(1,0)
			ON CONFLICT(profile_id) DO UPDATE SET review=0;
			ALTER TABLE listening_profiles ADD COLUMN ingest_review INTEGER NOT NULL DEFAULT 0`)
		// The current resolver also reads the rule tables of schema 32 (ISSUE-193); both stay empty and leave too.
		execSQL(t, s, `CREATE TABLE metadata_rules(id INTEGER,revision INTEGER,profile_id INTEGER,position INTEGER,field TEXT,
			operation TEXT,pattern TEXT,replacement TEXT,client TEXT,active INTEGER);
			CREATE TABLE ingest_normalizations(receipt_id TEXT,result TEXT,received_used INTEGER)`)
		for i, id := range []string{"queue-first", "queue-second"} {
			relayReceipt(t, s, 1, id, time.Unix(int64(1600000000+3600*i), 0))
		}
		resolveOccurrenceFixture(t, s, nil)
		resolveOccurrenceFixture(t, s, nil)
		require.Equal(t, 2, scalar(t, s, `SELECT count(*) FROM ingest_events WHERE profile_id=1 AND state='accepted'`))
		execSQL(t, s, `ALTER TABLE listening_profiles DROP COLUMN ingest_review;
			DROP TABLE metadata_rules; DROP TABLE ingest_normalizations`)
	}
	// The delete trigger keeps a destination row, so both tables are emptied in this order.
	execSQL(t, s, `DELETE FROM profile_relays`)
	execSQL(t, s, `DELETE FROM relay_destinations`)
	require.NoError(t, saveRelayBefore30(t, s, 1, "https://relay.test/prefix", "fictional-one"))
	require.NoError(t, saveRelayBefore30(t, s, 2, "https://else.test", "fictional-two"))
	require.NoError(t, saveRelayBefore30(t, s, 3, "https://gone.test", "fictional-three"))
	require.NoError(t, saveRelayBefore30(t, s, 3, "", ""))
	require.NoError(t, s.SetRelayPermission(t.Context(), 4, RelayPermission{HostPort: "relay.test:80", HTTP: true}))
	require.NoError(t, s.SetRelayPermission(t.Context(), 1,
		RelayPermission{HostPort: "relay.test:443", Prefix: netip.MustParsePrefix("10.0.0.1/32"), Private: true}))
	execSQL(t, s, `UPDATE relay_destinations SET awaiting_approval=0,generation=4,config_version=9,work_version=3,last_claim_at=12 WHERE profile_id=1;
		UPDATE relay_destinations SET pause_class='server',paused_until=77,backoff_count=2,lease_owner='sender',lease_until=95 WHERE profile_id=2`)
	now := time.Now().Unix()
	execSQL(t, s, `INSERT INTO integrations(id,profile_id,source_type,created_at) VALUES('relay:1',1,'listenbrainz-relay',0)
		ON CONFLICT(id) DO NOTHING`)
	// Queue the accepted listen under the current generation and keep one item of an older destination.
	execSQL(t, s, `DELETE FROM outbox WHERE profile_id=1`)
	for i, item := range []struct {
		id, state  string
		generation int
	}{{"queued", "pending", 4}, {"stale", "retryable", 3}} {
		execSQL(t, s, `INSERT INTO outbox(id,profile_id,destination_id,event_id,operation,delivery_key,state,created_at,next_attempt_at,format_version,relay_generation)
			SELECT ?1,1,'relay:1',event_id,'listen',?1,?2,?3,?3,1,?4 FROM ingest_events
			WHERE profile_id=1 AND state='accepted' ORDER BY receipt_id LIMIT 1 OFFSET ?5`, item.id, item.state, now, item.generation, i)
	}
	require.Equal(t, 1, scalar(t, s, `SELECT open_count FROM relay_destinations WHERE profile_id=1`))
	require.Equal(t, 2, scalar(t, s, `SELECT count(*) FROM outbox WHERE profile_id=1`))
}

// relayUpgradeDigests reads the relays and every table the delivery queue depends on.
func relayUpgradeDigests(t *testing.T, s *Sqlite, state string) map[string]any {
	t.Helper()
	digests := map[string]any{}
	for profile := 1; profile <= 4; profile++ {
		digests[fmt.Sprintf("relay %d", profile)] = relayState(t, s, state, profile)
	}
	for _, table := range []string{"outbox", "integrations", "relay_allowlist", "ingest_events", "sessions", "api_keys"} {
		columns := strings.Join(tableColumns(t, s, table), ",")
		digests[table] = queryDigest(t, s.db, fmt.Sprintf(`SELECT %s FROM %s ORDER BY %s`, columns, table, columns))
	}
	return digests
}

// upgradeThroughBootstrap runs the production upgrade on a copy and returns the published database.
func upgradeThroughBootstrap(t *testing.T, dir string) *Sqlite {
	t.Helper()
	path, err := bootstrap(dir, false)
	require.NoError(t, err)
	conn, err := openExisting(path)
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	require.NoError(t, checkDatabase(conn))
	upgraded := &Sqlite{db: conn}
	require.Equal(t, currentSchemaVersion, scalar(t, upgraded, `SELECT max(version_id) FROM goose_db_version`))
	require.Equal(t, 1, scalar(t, upgraded, `PRAGMA foreign_keys`))
	require.Zero(t, scalar(t, upgraded, `SELECT count(*) FROM pragma_foreign_key_check`))
	return upgraded
}

// requireUsableRelay delivers the queued item with the preserved credentials and admits a new listen.
func requireUsableRelay(t *testing.T, s *Sqlite) {
	t.Helper()
	now := time.Now().Add(time.Minute)
	batch, err := s.ClaimRelayBatch(t.Context(), now)
	require.NoError(t, err)
	require.EqualValues(t, 1, batch.Profile)
	require.Len(t, batch.Items, 1)
	require.Equal(t, "queued", batch.Items[0].ID)
	require.EqualValues(t, 4, batch.Generation)
	require.EqualValues(t, 9, batch.ConfigVersion)
	url, token, _, err := s.RelayTarget(t.Context(), batch)
	require.NoError(t, err)
	require.Equal(t, []string{"https://relay.test/prefix", "fictional-one"}, []string{url, token})
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM outbox WHERE id='stale' AND state='failed'
		AND json_extract(result,'$.reason')='destination_changed'`))
	// The rewritten admission trigger captures the approved generation only.
	relayReceipt(t, s, 1, "after-upgrade", now)
	relayReceipt(t, s, 2, "draft-after-upgrade", now)
	require.Equal(t, 4, scalar(t, s, `SELECT relay_admission_generation FROM ingest_events WHERE receipt_id='after-upgrade'`))
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM ingest_events WHERE receipt_id='draft-after-upgrade' AND relay_admission_generation IS NULL`))
}

// TestBootstrapRelaySingleTableFromV29 upgrades a database with relays and queued work through bootstrap.
func TestBootstrapRelaySingleTableFromV29(t *testing.T) {
	source, up, filename := seedSlimHistory(t)
	require.NoError(t, up(29))
	seedRelayQueue(t, source)
	dir := t.TempDir()
	path := filepath.Join(dir, "tunetrail.db")
	require.NoError(t, copyDatabase(filename, path))
	relays := relayUpgradeDigests(t, source, relayState29)
	listens := listenAndCatalogDigests(t, source)

	upgraded := upgradeThroughBootstrap(t, dir)
	require.Equal(t, relays, relayUpgradeDigests(t, upgraded, relayState30))
	require.Equal(t, listens, listenAndCatalogDigests(t, upgraded))
	backups, err := filepath.Glob(path + ".pre-ingest-*.bak")
	require.NoError(t, err)
	require.Len(t, backups, 1)
	backup, err := openExisting(backups[0])
	require.NoError(t, err)
	defer backup.Close()
	require.NoError(t, checkDatabase(backup))
	require.Equal(t, relays, relayUpgradeDigests(t, &Sqlite{db: backup}, relayState29))
	requireUsableRelay(t, upgraded)
}

// koitoV2 is a Koito v2 database with 300 listens and what its upgrade must keep.
type koitoV2 struct {
	dir     string
	counts  map[int]int
	listens map[int][32]byte
	catalog map[string][32]byte
}

// seedKoitoV2 writes a Koito v2 database for one administrator, or for an administrator and a user.
func seedKoitoV2(t *testing.T, users int) koitoV2 {
	t.Helper()
	store, _, source := migrationDB(t, 2)
	execSQL(t, store, `INSERT INTO users(id,username,role,password) VALUES(1,'first','admin',x'00')`)
	if users == 2 {
		execSQL(t, store, `INSERT INTO users(id,username,role,password) VALUES(2,'second','user',x'00')`)
	}
	seedMusic(t, store)
	v2 := koitoV2{dir: filepath.Dir(source), counts: map[int]int{}, listens: map[int][32]byte{}, catalog: map[string][32]byte{}}
	for n := range 300 {
		user := 1
		if users == 2 {
			user += n % 3 / 2
		}
		execSQL(t, store, `INSERT INTO listens(track_id,listened_at,user_id,client) VALUES(1,?,?,?)`, 1700000000+n, user, fmt.Sprintf("player-%d", n%5))
		v2.counts[user]++
	}
	for user := range v2.counts {
		v2.listens[user] = queryDigest(t, store.db, fmt.Sprintf(`SELECT track_id,listened_at,client FROM listens WHERE user_id=%d ORDER BY listened_at`, user))
	}
	for _, query := range []string{
		`SELECT id,musicbrainz_id,image FROM artists ORDER BY id`, `SELECT id,musicbrainz_id,image FROM releases ORDER BY id`,
		`SELECT id,release_id,musicbrainz_id,duration FROM tracks ORDER BY id`,
		`SELECT artist_id,alias,source,is_primary FROM artist_aliases ORDER BY artist_id,alias`,
		`SELECT artist_id,release_id,is_primary FROM artist_releases ORDER BY artist_id,release_id`,
	} {
		v2.catalog[query] = queryDigest(t, store.db, query)
	}
	return v2
}

// requireListens compares the listens that have no receipt, which are the ones that came from v2.
func (v2 koitoV2) requireListens(t *testing.T, s *Sqlite) {
	t.Helper()
	for user, count := range v2.counts {
		from := fmt.Sprintf(`FROM listens l JOIN listening_profiles p ON p.id=l.profile_id WHERE p.user_id=%d
			AND NOT EXISTS(SELECT 1 FROM ingest_events e WHERE e.profile_id=l.profile_id AND e.event_id=l.event_id)`, user)
		require.Equal(t, count, scalar(t, s, `SELECT count(*) `+from))
		require.Equal(t, v2.listens[user], queryDigest(t, s.db, `SELECT l.track_id,l.listened_at,l.client `+from+` ORDER BY l.listened_at`))
	}
}

func (v2 koitoV2) requireCatalog(t *testing.T, s *Sqlite) {
	t.Helper()
	for query, want := range v2.catalog {
		require.Equal(t, want, queryDigest(t, s.db, query), query)
	}
}

// TestBootstrapRelaySingleTableFromV2 follows a Koito v2 database to the current schema, with a relay
// configured on the way (schema 29) or by the environment on the first start of the final schema.
func TestBootstrapRelaySingleTableFromV2(t *testing.T) {
	t.Run("relay configured at schema 29", func(t *testing.T) {
		v2 := seedKoitoV2(t, 2)
		path, err := bootstrapAtVersion(v2.dir, false, 29)
		require.NoError(t, err)
		conn, err := openExisting(path)
		require.NoError(t, err)
		source := &Sqlite{db: conn}
		v2.requireListens(t, source)
		v2.requireCatalog(t, source)
		seedRelayQueue(t, source)
		relays := relayUpgradeDigests(t, source, relayState29)
		listens := listenAndCatalogDigests(t, source)
		require.NoError(t, conn.Close())

		upgraded := upgradeThroughBootstrap(t, v2.dir)
		require.Equal(t, relays, relayUpgradeDigests(t, upgraded, relayState30))
		require.Equal(t, listens, listenAndCatalogDigests(t, upgraded))
		v2.requireListens(t, upgraded)
		require.NoError(t, upgraded.SetIngestReview(t.Context(), 1, false))
		requireUsableRelay(t, upgraded)
	})
	t.Run("relay from the environment", func(t *testing.T) {
		v2 := seedKoitoV2(t, 1)
		upgraded := upgradeThroughBootstrap(t, v2.dir)
		require.NoError(t, upgraded.InitializeLegacyRelay(t.Context(), "HTTPS://8.8.8.8:443/prefix", "fictional"))
		url, token, err := upgraded.GetProfileRelay(t.Context(), 1)
		require.NoError(t, err)
		require.Equal(t, []string{"https://8.8.8.8/prefix", "fictional"}, []string{url, token})
		v2.requireListens(t, upgraded)
		v2.requireCatalog(t, upgraded)
	})
}

// TestRelaySingleTableMigrationSchema compares both schemas object by object and keeps trigger order.
func TestRelaySingleTableMigrationSchema(t *testing.T) {
	s, provider, _ := migrationDB(t, 29)
	objects := func() map[string]string {
		rows, err := s.db.Query(`SELECT type||' '||name,coalesce(sql,'') FROM sqlite_schema`)
		require.NoError(t, err)
		defer rows.Close()
		result := map[string]string{}
		for rows.Next() {
			var name, ddl string
			require.NoError(t, rows.Scan(&name, &ddl))
			result[name] = ddl
		}
		require.NoError(t, rows.Err())
		return result
	}
	before, order := objects(), creationOrder(t, s)
	_, err := provider.UpTo(t.Context(), 30)
	require.NoError(t, err)
	after := objects()
	var removed, changed []string
	for name, ddl := range before {
		got, ok := after[name]
		switch {
		case !ok:
			removed = append(removed, name)
		case got != ddl:
			changed = append(changed, name)
		}
	}
	for name := range after {
		require.Contains(t, before, name, "migration 030 adds no object")
	}
	slices.Sort(removed)
	slices.Sort(changed)
	want := []string{"table profile_relays"}
	for _, trigger := range relaySyncTriggers {
		want = append(want, "trigger "+trigger)
	}
	require.Equal(t, want, removed)
	require.Equal(t, []string{"table relay_destinations", "trigger trg_relay_admission_generation"}, changed)
	order = slices.DeleteFunc(order, func(line string) bool { return strings.HasPrefix(line, "profile_relays ") })
	require.Equal(t, order, creationOrder(t, s))
	require.NoError(t, checkDatabase(s.db))
	_, err = provider.DownTo(t.Context(), 29)
	require.ErrorContains(t, err, "restore_verified_backup")
	require.Equal(t, 30, scalar(t, s, `SELECT max(version_id) FROM goose_db_version`))
}

// TestRelaySingleTableMigrationRefusals keeps schema 29 untouched when the upgrade cannot be trusted.
func TestRelaySingleTableMigrationRefusals(t *testing.T) {
	for _, tc := range []struct{ name, damage, repair, message string }{
		{"relay without queue state", `DELETE FROM relay_destinations WHERE profile_id=2`,
			`INSERT INTO relay_destinations(profile_id,awaiting_approval) VALUES(2,1)`, "relay_destination_missing"},
		// The final foreign key check cannot create its table while this one exists on the connection.
		{"late failure", `CREATE TEMP TABLE migration205_check(blocker)`, `DROP TABLE temp.migration205_check`, "migration205_check"},
		{"broken relationship", `PRAGMA foreign_keys=OFF;
			INSERT INTO occurrence_credits(occurrence_id,position,name) VALUES(987654,0,'Orphan'); PRAGMA foreign_keys=ON`,
			`DELETE FROM occurrence_credits WHERE occurrence_id=987654`, "CHECK constraint failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, up, _ := seedSlimHistory(t)
			require.NoError(t, up(29))
			seedRelayQueue(t, s)
			execSQL(t, s, tc.damage)
			snapshot := func() map[string][32]byte {
				state := map[string][32]byte{"schema": queryDigest(t, s.db, `SELECT type,name,sql FROM sqlite_schema ORDER BY type,name`)}
				for _, table := range schemaNames(t, s, "table") {
					columns := strings.Join(tableColumns(t, s, table), ",")
					state[table] = queryDigest(t, s.db, fmt.Sprintf(`SELECT %s FROM %s ORDER BY %s`, columns, table, columns))
				}
				return state
			}
			before := snapshot()
			require.ErrorContains(t, up(30), tc.message)
			require.Equal(t, before, snapshot())
			require.Equal(t, 29, scalar(t, s, `SELECT max(version_id) FROM goose_db_version`))
			execSQL(t, s, tc.repair)
			require.NoError(t, up(30))
			require.NoError(t, checkDatabase(s.db))
		})
	}
}
