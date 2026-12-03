// Package sqlite keeps the storage adapter. This file holds the exception list
// of the static profile-isolation audit (TestProfileIsolation, ISSUE-211).
//
// Every entry justifies one production statement that touches a table with a
// profile_id column without naming profile_id in its SQL text. The statement
// text is compared after whitespace normalization and must match a current
// statement exactly: the test fails while an entry is stale, and when a
// justification is empty. The accepted categories are shared catalog
// maintenance, administration, retention/health routines and origin-scoped
// workers (see backlog/evidencias/issue-211/DESENHO.md); every other statement
// must filter by profile_id.
package sqlite

// profileIsolationException is one justified exception of the audit.
type profileIsolationException struct {
	file   string // file where the statement is written, relative to the module root
	table  string // the profile table the statement touches
	stmt   string // the normalized statement text, matched exactly
	reason string // one-sentence justification; must not be empty
}

// profileIsolationExceptions lists the exceptions, one per statement, reviewed
// against the contract of ISSUE-211 and documented in
// backlog/evidencias/issue-211/DESENHO.md.
var profileIsolationExceptions = []profileIsolationException{
	// Shared catalog: mappings, merges and planning work across profiles by design.
	{
		file:   "internal/db/sqlite/archive.go",
		table:  "archive_catalog",
		stmt:   `SELECT m.local_id FROM archive_catalog m JOIN t ON t.id=m.local_id WHERE m.namespace=? AND m.kind=? AND m.source_id=? AND m.trusted=1 LIMIT 1`,
		reason: "shared verified catalog mapping reused across destinations by administrator restores only; the per-profile path (ownMapping) filters by profile_id",
	},
	{
		file:   "internal/db/sqlite/metadata_merge.go",
		table:  "listens",
		stmt:   `DELETE FROM metadata_values WHERE artist_id=? AND event_id IN (SELECT event_id FROM listens WHERE track_id=?) AND NOT EXISTS (SELECT 1 FROM occurrence_credits WHERE occurrence_id=? AND artist_id=?)`,
		reason: "catalog edit removes the uncredited artist declarations of every profile that heard the track, the designed propagation of a merge",
	},
	{
		file:   "internal/db/sqlite/metadata_merge.go",
		table:  "metadata_values",
		stmt:   `DELETE FROM metadata_values WHERE artist_id=? AND event_id IN (SELECT event_id FROM listens WHERE track_id=?) AND NOT EXISTS (SELECT 1 FROM occurrence_credits WHERE occurrence_id=? AND artist_id=?)`,
		reason: "catalog edit removes the uncredited artist declarations of every profile that heard the track, the designed propagation of a merge",
	},
	{
		file:   "internal/db/sqlite/mutation_plan.go",
		table:  "listens",
		stmt:   `SELECT COUNT(*) FROM listens WHERE track_id IN (SELECT id FROM occurrences WHERE id=?)`,
		reason: "mutation planning counts listens across every profile to size the impact of a catalog merge before it runs",
	},
	{
		file:   "internal/db/sqlite/mutation_plan.go",
		table:  "listens",
		stmt:   `SELECT COUNT(*) FROM listens WHERE track_id IN (SELECT id FROM occurrences WHERE recording_id=(SELECT recording_id FROM occurrences WHERE id=?))`,
		reason: "mutation planning counts listens across every profile to size the impact of a catalog merge before it runs",
	},
	{
		file:   "internal/db/sqlite/mutation_plan.go",
		table:  "listens",
		stmt:   `SELECT COUNT(*) FROM listens WHERE track_id IN (SELECT id FROM tracks WHERE release_id=?)`,
		reason: "mutation planning counts listens across every profile to size the impact of a catalog merge before it runs",
	},
	{
		file:   "internal/db/sqlite/mutation_plan.go",
		table:  "listens",
		stmt:   `SELECT COUNT(*) FROM listens WHERE track_id IN (SELECT track_id FROM artist_tracks WHERE artist_id=? UNION SELECT occurrence_id FROM occurrence_credits WHERE artist_id=? UNION SELECT id FROM tracks WHERE release_id IN (SELECT release_id FROM artist_releases WHERE artist_id=?))`,
		reason: "mutation planning counts listens across every profile to size the impact of a catalog merge before it runs",
	},
	{
		file:   "internal/db/sqlite/mutation_plan.go",
		table:  "listens",
		stmt:   `SELECT COUNT(*) FROM listens WHERE track_id IN (SELECT id FROM tracks WHERE release_id IN (SELECT ar.release_id FROM artist_releases ar WHERE ar.artist_id=? AND NOT EXISTS (SELECT 1 FROM artist_releases other WHERE other.release_id=ar.release_id AND other.artist_id<>?)))`,
		reason: "mutation planning counts listens across every profile to size the impact of a catalog merge before it runs",
	},

	// Administration: root-only global operations.
	{
		file:   "internal/db/sqlite/sqlite.go",
		table:  "listens",
		stmt:   `DELETE FROM listens`,
		reason: "root-only PurgeAllData wipes the whole database; authorization (ManageServer) sits in admin.PurgeData",
	},
	{
		file:   "internal/db/sqlite/sqlite.go",
		table:  "ingest_events",
		stmt:   `DELETE FROM ingest_events`,
		reason: "root-only PurgeAllData wipes the whole database; authorization (ManageServer) sits in admin.PurgeData",
	},
	{
		file:   "internal/db/sqlite/sqlite.go",
		table:  "ingest_discards",
		stmt:   `DELETE FROM ingest_discards`,
		reason: "root-only PurgeAllData wipes the whole database; authorization (ManageServer) sits in admin.PurgeData",
	},

	// Retention and health routines: global repair, policy and workers.
	{
		file:   "internal/db/sqlite/enrichment_instance_repair.go",
		table:  "descriptive_metadata",
		stmt:   `DELETE FROM descriptive_metadata WHERE id=?`,
		reason: "startup repair of legacy MusicBrainz instances drops only rows its own global scan proved to be exact duplicates, regardless of profile",
	},
	{
		file:   "internal/db/sqlite/enrichment_instance_repair.go",
		table:  "descriptive_metadata",
		stmt:   `UPDATE descriptive_metadata SET source_id=? WHERE id=?`,
		reason: "startup repair of legacy MusicBrainz instances repoints rows its own global scan selected, regardless of profile",
	},
	{
		file:   "internal/db/sqlite/enrichment_instance_repair.go",
		table:  "enrichment_absences",
		stmt:   `UPDATE enrichment_absences SET source_id=? WHERE id=?`,
		reason: "startup repair of legacy MusicBrainz instances repoints rows its own global scan selected, regardless of profile",
	},
	{
		file:   "internal/db/sqlite/enrichment_instance_repair.go",
		table:  "enrichment_absences",
		stmt:   `UPDATE enrichment_absences SET partial=?,mbid=?,group_mbid=? WHERE id=?`,
		reason: "startup repair of legacy MusicBrainz instances merges rows its own global scan proved duplicates, regardless of profile",
	},
	{
		file:   "internal/db/sqlite/enrichment_instance_repair.go",
		table:  "enrichment_absences",
		stmt:   `DELETE FROM enrichment_absences WHERE id=?`,
		reason: "startup repair of legacy MusicBrainz instances drops only rows its own global scan proved to be exact duplicates, regardless of profile",
	},
	{
		file:   "internal/db/sqlite/enrichment_instance_repair.go",
		table:  "metadata_values",
		stmt:   `UPDATE metadata_values SET instance=? WHERE id=?`,
		reason: "startup repair of legacy MusicBrainz instances rewrites rows its own global scan selected, regardless of profile",
	},
	{
		file:   "internal/db/sqlite/enrichment_instance_repair.go",
		table:  "metadata_values",
		stmt:   `UPDATE metadata_values SET observed_at=? WHERE id=?`,
		reason: "startup repair of legacy MusicBrainz instances keeps the earliest observation of rows its own global scan merged, regardless of profile",
	},
	{
		file:   "internal/db/sqlite/enrichment_instance_repair.go",
		table:  "metadata_values",
		stmt:   `DELETE FROM metadata_values WHERE id=?`,
		reason: "startup repair of legacy MusicBrainz instances drops only rows its own global scan proved to be exact duplicates, regardless of profile",
	},
	{
		file:   "internal/db/sqlite/relay_schema.go",
		table:  "relay_destinations",
		stmt:   `UPDATE relay_destinations SET pause_class='transient:dns_resolution_failed:',paused_until=unixepoch()+30 WHERE pause_class LIKE 'policy_blocked:dns_resolution_failed:%'`,
		reason: "startup relay health routine recovers every destination from a legacy pause state, a global policy repair",
	},
	{
		file:   "internal/db/sqlite/relay_schema.go",
		table:  "relay_destinations",
		stmt:   `UPDATE relay_destinations SET awaiting_approval=0 WHERE awaiting_approval=1 AND pause_class IS NOT 'disabled'`,
		reason: "startup relay health routine turns on drafts left by earlier versions on every profile, a global state repair (ISSUE-268)",
	},
	{
		file:   "internal/db/sqlite/relay_schema.go",
		table:  "relay_destinations",
		stmt:   `UPDATE relay_destinations SET pause_class=NULL,paused_until=NULL,config_version=config_version+1 WHERE pause_class='policy_blocked' OR (? AND (pause_class LIKE 'policy_blocked:http_not_allowed:%' OR pause_class='policy_blocked:seed_skipped_non_admin:')) OR (? AND pause_class LIKE 'policy_blocked:private_network_not_allowed:%')`,
		reason: "startup relay health routine lifts policy pauses on every destination whose network policy the server now allows, a global state repair",
	},
	{
		file:   "internal/db/sqlite/enrichment_history.go",
		table:  "relay_destinations",
		stmt:   `SELECT EXISTS(SELECT 1 FROM enrichment_providers WHERE enabled=1 AND available=1 AND (eligibility='configured' OR eligibility='profile-relay' AND EXISTS(SELECT 1 FROM relay_destinations WHERE awaiting_approval=0 AND token<>'' AND url=? AND (pause_class IS NULL OR paused_until<=unixepoch()))))`,
		reason: "site-wide capability probe that gates the worker, while the eligibility recheck under the writer lock filters by profile_id",
	},
	{
		file:   "internal/db/sqlite/enrichment.go",
		table:  "ingest_events",
		stmt:   `SELECT receipt_id FROM enrichment_jobs WHERE ((state='found' AND lease='metadata-retry' AND lease_until<=?1) OR state='pending' OR (state='working' AND lease_until<=?1) OR (state IN ('failed','found') AND (lease_until IS NULL OR lease_until<=?1) AND EXISTS(SELECT 1 FROM enrichment_provider_runs r WHERE r.receipt_id=enrichment_jobs.receipt_id AND r.state='failed' AND r.finished_at<=?1-60))) AND EXISTS (SELECT 1 FROM ingest_events e WHERE e.receipt_id=enrichment_jobs.receipt_id AND e.source_type<>'enrichment-history') ORDER BY rowid LIMIT 1`,
		reason: "global enrichment worker claims jobs by receipt_id (the unique key of ingest_events) and loads the profile only after the claim",
	},
	{
		file:   "internal/db/sqlite/enrichment.go",
		table:  "ingest_events",
		stmt:   `SELECT receipt_id FROM enrichment_jobs WHERE ((state='found' AND lease='metadata-retry' AND lease_until<=?1) OR state='pending' OR (state='working' AND lease_until<=?1) OR (state IN ('failed','found') AND (lease_until IS NULL OR lease_until<=?1) AND EXISTS(SELECT 1 FROM enrichment_provider_runs r WHERE r.receipt_id=enrichment_jobs.receipt_id AND r.state='failed' AND r.finished_at<=?1-60))) AND EXISTS (SELECT 1 FROM ingest_events e WHERE e.receipt_id=enrichment_jobs.receipt_id AND e.source_type='enrichment-history') ORDER BY rowid LIMIT 1`,
		reason: "global enrichment worker claims jobs by receipt_id (the unique key of ingest_events) and loads the profile only after the claim",
	},
	{
		file:   "internal/db/sqlite/ingest_resolve.go",
		table:  "ingest_events",
		stmt:   `SELECT receipt_id FROM ingest_events INDEXED BY idx_ingest_resolver_queue WHERE parked_at IS NULL AND state IN ('received','retryable') AND coalesce(next_attempt_at,0)<=? AND coalesce(lease_until,0)<=? ORDER BY received_at,receipt_id LIMIT 1`,
		reason: "global resolver queue claims the next due receipt across profiles; the claimed row is revalidated under the writer lock with its profile",
	},
	{
		file:   "internal/db/sqlite/exports.go",
		table:  "listens",
		stmt:   `SELECT coalesce(max(export_sequence),0) FROM listens`,
		reason: "reads only the global sequence ceiling to freeze the export pages, never rows of another profile (exportPageQuery filters by profile_id)",
	},

	// Dead legacy code without production callers; see backlog/evidencias/issue-211/ACHADOS.md.
	{
		file:   "internal/db/sqlite/user.go",
		table:  "api_keys",
		stmt:   `SELECT u.id, u.username, u.role, u.password, u.status FROM users u JOIN api_keys ak ON u.id = ak.user_id WHERE ak.key = ? LIMIT 1`,
		reason: "legacy API-key attribution lookup has no production callers and must be removed or profile-scoped; flagged in ACHADOS.md",
	},
	{
		file:   "internal/db/sqlite/user.go",
		table:  "api_keys",
		stmt:   `UPDATE api_keys SET label = ? WHERE id = ? AND user_id = ?`,
		reason: "legacy key-label update has no production callers (live path is UpdateProfileApiKeyLabel) and must be removed or profile-scoped; flagged in ACHADOS.md",
	},
	{
		file:   "internal/db/sqlite/user.go",
		table:  "api_keys",
		stmt:   `DELETE FROM api_keys WHERE id = ?`,
		reason: "legacy key deletion has no production callers (live path is DeleteProfileApiKey) and must be removed or profile-scoped; flagged in ACHADOS.md",
	},
}
