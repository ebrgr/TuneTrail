-- +goose Up
-- ISSUE-203: remove unused structures and the receipt columns that only held pre-release values.
-- Receipts written by pre-release versions are discarded (decision-014); listens, catalog and
-- profiles are kept. This runs while every old trigger exists, so summaries and queue counters
-- follow the deletions. Delivery rows leave only when no accepted receipt supports their event.
CREATE TEMP TABLE stage203_dropped_events AS
    SELECT DISTINCT profile_id,event_id FROM ingest_events
    WHERE event_id IS NOT NULL AND (resolver_variant='v9' OR delivery_policy='legacy' OR mode<>'active');
DELETE FROM ingest_events WHERE resolver_variant='v9' OR delivery_policy='legacy' OR mode<>'active';
DELETE FROM outbox WHERE (profile_id,event_id) IN (SELECT profile_id,event_id FROM stage203_dropped_events)
    AND NOT EXISTS (SELECT 1 FROM ingest_events e
        WHERE e.profile_id=outbox.profile_id AND e.event_id=outbox.event_id AND e.state='accepted');
DROP TABLE stage203_dropped_events;
-- Every trigger is dropped and recreated in its original order, which keeps the firing order.
-- The columns cannot be dropped while any trigger refers to them or to a removed table.
DROP TRIGGER trg_delete_orphan_releases;
DROP TRIGGER trg_profile_owner_required;
DROP TRIGGER trg_profile_owner_immutable;
DROP TRIGGER trg_last_admin_delete;
DROP TRIGGER trg_last_admin_demote;
DROP TRIGGER trg_ingest_observation_immutable;
DROP TRIGGER trg_ingest_snapshot_immutable;
DROP TRIGGER trg_identity_track_insert;
DROP TRIGGER trg_identity_track_update;
DROP TRIGGER trg_identity_track_delete;
DROP TRIGGER trg_identity_recording_orphan;
DROP TRIGGER trg_identity_track_id_immutable;
DROP TRIGGER trg_identity_event_id_immutable;
DROP TRIGGER trg_ingest_revision_active_insert;
DROP TRIGGER trg_outbox_active_insert;
DROP TRIGGER trg_ingest_resolver_variant_immutable;
DROP TRIGGER trg_identity_occurrence_insert;
DROP TRIGGER trg_identity_occurrence_bridge_update;
DROP TRIGGER trg_identity_listen_origin_insert;
DROP TRIGGER trg_identity_listen_origin_immutable;
DROP TRIGGER trg_identity_track_recording_mbid;
DROP TRIGGER trg_identity_listen_occurrence_guard;
DROP TRIGGER trg_ingest_link_insert;
DROP TRIGGER trg_ingest_link_update;
DROP TRIGGER trg_ingest_resolution_version;
DROP TRIGGER trg_identity_listen_sync_v9;
DROP TRIGGER trg_occurrence_link_origin_insert;
DROP TRIGGER trg_occurrence_link_origin_update;
DROP TRIGGER trg_occurrence_linked_release_guard;
DROP TRIGGER trg_relay_archive_sent;
DROP TRIGGER trg_ingest_event_shadow_insert;
DROP TRIGGER trg_ingest_event_mode_update;
DROP TRIGGER trg_relay_active_policy;
DROP TRIGGER trg_relay_destination_insert;
DROP TRIGGER trg_relay_destination_update;
DROP TRIGGER trg_relay_destination_delete;
DROP TRIGGER trg_relay_count_insert;
DROP TRIGGER trg_relay_count_update;
DROP TRIGGER trg_relay_count_delete;
DROP TRIGGER trg_relay_policy_one_way;
DROP TRIGGER trg_archive_artist_delete;
DROP TRIGGER trg_archive_release_delete;
DROP TRIGGER trg_identity_occurrence_recording_guard;
DROP TRIGGER trg_recording_move_revisions;
DROP TRIGGER trg_listen_export_order;
DROP TRIGGER trg_ingest_source_admit;
DROP TRIGGER trg_ingest_source_delete;
DROP TRIGGER trg_api_key_profile_immutable;
DROP TRIGGER trg_ingest_inbox_insert;
DROP TRIGGER trg_ingest_inbox_delete;
DROP TRIGGER trg_ingest_inbox_update;
DROP TRIGGER trg_occurrence_receipt_admission;
DROP TRIGGER trg_relay_draft_insert;
DROP TRIGGER trg_relay_draft_change;
DROP TRIGGER trg_relay_admission_generation;
DROP TRIGGER trg_enrichment_received_credit_insert;
DROP TRIGGER trg_enrichment_received_credit_update;
DROP TRIGGER trg_metadata_scope_insert;
DROP TRIGGER trg_metadata_scope_update;
DROP TRIGGER trg_metadata_recording_reconcile;
DROP TRIGGER trg_enrichment_enqueue;
DROP TRIGGER trg_descriptive_scope_insert;
DROP TRIGGER trg_descriptive_scope_update;
DROP TRIGGER trg_descriptive_listen_delete;
DROP TRIGGER trg_descriptive_occurrence_delete;
DROP TRIGGER trg_descriptive_track_delete;
-- Dropping a parent table cascades to its children, so they are staged and dropped first.
CREATE TEMP TABLE stage203_enrichment_provider_runs AS SELECT * FROM enrichment_provider_runs;
CREATE TEMP TABLE stage203_enrichment_jobs AS SELECT * FROM enrichment_jobs;
CREATE TEMP TABLE stage203_enrichment_received_artist_credits AS SELECT * FROM enrichment_received_artist_credits;
CREATE TEMP TABLE stage203_ingest_observations AS SELECT * FROM ingest_observations;
CREATE TEMP TABLE stage203_ingest_revisions AS SELECT * FROM ingest_revisions;
DROP TABLE enrichment_provider_runs;
DROP TABLE enrichment_jobs;
DROP TABLE enrichment_received_artist_credits;
DROP TABLE ingest_observations;
DROP TABLE ingest_revisions;
DROP TABLE outbox_details;
DROP TABLE relay_sent_archive;
DROP TABLE ingest_event_details;
DROP TABLE relay_delivery_gate;
CREATE TEMP TABLE stage203_events AS SELECT receipt_id,profile_id,source_instance_id,schema_version,source_type,adapter_version,batch_id,item_ordinal,operation,received_at,external_namespace,external_event_id,external_id_trusted,client_idempotency_key,batch_digest,file_digest,file_format,format_version,listened_at,original_time,time_precision,time_semantics,original_offset,original_snapshot,snapshot_digest,digest_version,state,identity_status,duplicate_decision,reason_codes,evidence,rule_version,resolution_version,resolved_at,event_id,occurrence_id,recording_id,attempt_count,next_attempt_at,lease_owner,lease_until,work_version,closed_at,parked_at,park_reason,retry_attempt_base,claim_attempt_base,reprocessed_at,reprocessed_by,api_key_id,relay_admission_generation FROM ingest_events;
DROP TABLE ingest_events;
CREATE TABLE ingest_events (receipt_id TEXT PRIMARY KEY NOT NULL CHECK(length(receipt_id)>0),
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    source_instance_id TEXT NOT NULL,
    schema_version INTEGER NOT NULL CHECK(schema_version>0),
    source_type TEXT NOT NULL CHECK(length(source_type)>0),
    adapter_version TEXT NOT NULL CHECK(length(adapter_version)>0),
    batch_id TEXT NOT NULL CHECK(length(batch_id)>0),
    item_ordinal INTEGER NOT NULL CHECK(item_ordinal>=0),
    operation TEXT NOT NULL CHECK(length(operation)>0),
    received_at INTEGER NOT NULL,
    external_namespace TEXT CHECK(external_namespace IS NULL OR length(external_namespace)>0),
    external_event_id TEXT CHECK(external_event_id IS NULL OR length(external_event_id)>0),
    external_id_trusted INTEGER NOT NULL DEFAULT 0 CHECK(external_id_trusted IN (0,1)),
    client_idempotency_key TEXT CHECK(client_idempotency_key IS NULL OR length(client_idempotency_key)>0),
    batch_digest TEXT,
    file_digest TEXT CHECK(file_digest IS NULL OR (length(file_digest)=64 AND file_digest NOT GLOB '*[^0-9a-f]*')),
    file_format TEXT,
    format_version TEXT,
    listened_at TEXT,
    original_time TEXT,
    time_precision TEXT NOT NULL CHECK(time_precision IN ('unknown','second','millisecond','microsecond','nanosecond','minute','estimated')),
    time_semantics TEXT NOT NULL CHECK(time_semantics IN ('start','end','unknown')),
    original_offset TEXT,
    original_snapshot TEXT NOT NULL CHECK(json_valid(original_snapshot) AND json_type(original_snapshot)='object'),
    snapshot_digest TEXT NOT NULL CHECK(length(snapshot_digest)>0),
    digest_version TEXT NOT NULL CHECK(length(digest_version)>0),
    state TEXT NOT NULL DEFAULT 'received' CHECK(state IN ('received','pending_identity','pending_duplicate','invalid','accepted','duplicate','retryable')),
    identity_status TEXT NOT NULL DEFAULT 'unresolved' CHECK(identity_status IN ('unresolved','pending','invalid','resolved')),
    duplicate_decision TEXT CHECK(duplicate_decision IN ('same','different','review')),
    reason_codes TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(reason_codes) AND json_type(reason_codes)='array'),
    evidence TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(evidence) AND json_type(evidence)='object'),
    rule_version TEXT,
    resolution_version INTEGER NOT NULL DEFAULT 0 CHECK(resolution_version>=0),
    resolved_at INTEGER,
    event_id TEXT,
    occurrence_id INTEGER REFERENCES occurrences(id) ON DELETE SET NULL,
    recording_id INTEGER REFERENCES recordings(id) ON DELETE SET NULL,
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK(attempt_count>=0),
    next_attempt_at INTEGER,
    lease_owner TEXT,
    lease_until INTEGER,
    work_version INTEGER NOT NULL DEFAULT 0 CHECK(work_version>=0),
    closed_at INTEGER,
    parked_at INTEGER,
    park_reason TEXT
    CHECK((parked_at IS NULL AND park_reason IS NULL) OR
          (parked_at IS NOT NULL AND park_reason IS NOT NULL
           AND state='retryable' AND closed_at IS NULL AND lease_owner IS NULL AND lease_until IS NULL)),
    retry_attempt_base INTEGER NOT NULL DEFAULT 0
    CHECK(retry_attempt_base BETWEEN 0 AND attempt_count),
    health_source TEXT GENERATED ALWAYS AS (coalesce(file_format,source_type)) VIRTUAL,
    health_client TEXT GENERATED ALWAYS AS (
    substr(coalesce(CASE WHEN json_valid(original_snapshot) THEN
        CASE WHEN json_type(original_snapshot,'$.client')='text' THEN json_extract(original_snapshot,'$.client') END
    END,''),1,120)
) VIRTUAL,
    claim_attempt_base INTEGER NOT NULL DEFAULT 0
    CHECK(claim_attempt_base BETWEEN 0 AND attempt_count),
    reprocessed_at INTEGER,
    reprocessed_by INTEGER
    CHECK((reprocessed_at IS NULL AND reprocessed_by IS NULL) OR
          (reprocessed_at IS NOT NULL AND reprocessed_by IS NOT NULL AND reprocessed_by>0)),
    api_key_id INTEGER,
    inbox_key INTEGER GENERATED ALWAYS AS (
    CASE WHEN source_type='file' THEN -1 ELSE coalesce(api_key_id,0) END
) VIRTUAL,
    inbox_metadata INTEGER GENERATED ALWAYS AS (
    CASE
        WHEN NOT json_valid(original_snapshot) THEN 1
        WHEN json_type(original_snapshot,'$.title') IS NOT 'text'
          OR json_type(original_snapshot,'$.artist') IS NOT 'text'
          OR trim(json_extract(original_snapshot,'$.title'))=''
          OR trim(json_extract(original_snapshot,'$.artist'))='' THEN 1
        WHEN trim(coalesce(json_extract(original_snapshot,'$.release'),''))=''
          OR coalesce(nullif(json_extract(original_snapshot,'$.recording_mbid'),''),nullif(json_extract(original_snapshot,'$.mapped_recording_mbid'),'')) IS NULL
          OR coalesce(nullif(json_extract(original_snapshot,'$.release_mbid'),''),nullif(json_extract(original_snapshot,'$.mapped_release_mbid'),'')) IS NULL
          OR (coalesce(json_array_length(original_snapshot,'$.artist_mbids'),0)=0
              AND coalesce(json_array_length(original_snapshot,'$.mapped_artist_mbids'),0)=0
              AND coalesce(json_array_length(original_snapshot,'$.artist_mbid_mappings'),0)=0)
          OR coalesce(CAST(json_extract(original_snapshot,'$.duration_ms') AS INTEGER),0)<=0 THEN 2
        ELSE 0
    END
) VIRTUAL,
    relay_admission_generation INTEGER,
    UNIQUE(profile_id,receipt_id),
    FOREIGN KEY(profile_id,event_id) REFERENCES listens(profile_id,event_id) ON DELETE CASCADE,
    CHECK((state IN ('accepted','duplicate'))=(event_id IS NOT NULL)),
    FOREIGN KEY(profile_id,source_instance_id) REFERENCES integrations(profile_id,id) ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED,
    CHECK(external_id_trusted=0 OR (external_namespace IS NOT NULL AND external_event_id IS NOT NULL)),
    CHECK((external_namespace IS NULL)=(external_event_id IS NULL)),
    CHECK(client_idempotency_key IS NULL OR (batch_digest IS NOT NULL AND length(batch_digest)>0)),
    CHECK((file_digest IS NULL AND file_format IS NULL AND format_version IS NULL) OR
          (file_digest IS NOT NULL AND file_format IS NOT NULL AND length(file_format)>0 AND format_version IS NOT NULL AND length(format_version)>0)),
    CHECK((lease_owner IS NULL)=(lease_until IS NULL)),
    CHECK(closed_at IS NULL OR state IN ('invalid','accepted','duplicate')),
    CHECK(state!='invalid' OR (rule_version IS NOT NULL AND json_array_length(reason_codes)>0)));
INSERT INTO ingest_events(receipt_id,profile_id,source_instance_id,schema_version,source_type,adapter_version,batch_id,item_ordinal,operation,received_at,external_namespace,external_event_id,external_id_trusted,client_idempotency_key,batch_digest,file_digest,file_format,format_version,listened_at,original_time,time_precision,time_semantics,original_offset,original_snapshot,snapshot_digest,digest_version,state,identity_status,duplicate_decision,reason_codes,evidence,rule_version,resolution_version,resolved_at,event_id,occurrence_id,recording_id,attempt_count,next_attempt_at,lease_owner,lease_until,work_version,closed_at,parked_at,park_reason,retry_attempt_base,claim_attempt_base,reprocessed_at,reprocessed_by,api_key_id,relay_admission_generation) SELECT * FROM stage203_events;
DROP TABLE stage203_events;
CREATE TABLE ingest_revisions (
    profile_id INTEGER NOT NULL,
    receipt_id TEXT NOT NULL,
    resolution_version INTEGER NOT NULL CHECK(resolution_version>0),
    author TEXT NOT NULL CHECK(length(author)>0),
    decision TEXT NOT NULL CHECK(decision IN ('same','different','review','invalid')),
    reason_codes TEXT NOT NULL CHECK(json_valid(reason_codes) AND json_type(reason_codes)='array' AND json_array_length(reason_codes)>0),
    evidence TEXT NOT NULL CHECK(json_valid(evidence) AND json_type(evidence)='object'),
    rule_version TEXT NOT NULL CHECK(length(rule_version)>0),
    created_at INTEGER NOT NULL,
    PRIMARY KEY(profile_id,receipt_id,resolution_version),
    FOREIGN KEY(profile_id,receipt_id) REFERENCES ingest_events(profile_id,receipt_id) ON DELETE CASCADE
);
INSERT INTO ingest_revisions SELECT * FROM stage203_ingest_revisions;
DROP TABLE stage203_ingest_revisions;
CREATE TABLE ingest_observations (
    id TEXT PRIMARY KEY NOT NULL CHECK(length(id)>0),
    profile_id INTEGER NOT NULL,
    receipt_id TEXT NOT NULL,
    schema_version INTEGER NOT NULL CHECK(schema_version>0),
    snapshot_digest TEXT NOT NULL CHECK(length(snapshot_digest)>0),
    digest_version TEXT NOT NULL CHECK(length(digest_version)>0),
    original_snapshot TEXT NOT NULL CHECK(json_valid(original_snapshot) AND json_type(original_snapshot)='object'),
    received_at INTEGER NOT NULL,
    closed_at INTEGER,
    protected INTEGER NOT NULL DEFAULT 0 CHECK(protected IN (0,1)),
    UNIQUE(profile_id,receipt_id,digest_version,snapshot_digest),
    FOREIGN KEY(profile_id,receipt_id) REFERENCES ingest_events(profile_id,receipt_id) ON DELETE CASCADE
);
INSERT INTO ingest_observations SELECT * FROM stage203_ingest_observations;
DROP TABLE stage203_ingest_observations;
CREATE TABLE enrichment_received_artist_credits (
    receipt_id TEXT NOT NULL REFERENCES ingest_events(receipt_id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    profile_id INTEGER NOT NULL,
    occurrence_id INTEGER NOT NULL,
    PRIMARY KEY(receipt_id,name)
) WITHOUT ROWID;
INSERT INTO enrichment_received_artist_credits SELECT * FROM stage203_enrichment_received_artist_credits;
DROP TABLE stage203_enrichment_received_artist_credits;
CREATE TABLE enrichment_jobs (
    receipt_id TEXT PRIMARY KEY REFERENCES ingest_events(receipt_id) ON DELETE CASCADE,
    state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','working','found','absent','ambiguous','disabled','failed')),
    lease TEXT,
    lease_until INTEGER,
    attempts INTEGER NOT NULL DEFAULT 0 CHECK(attempts>=0),
    instance TEXT,
    CHECK((lease IS NULL)=(lease_until IS NULL))
);
INSERT INTO enrichment_jobs SELECT * FROM stage203_enrichment_jobs;
DROP TABLE stage203_enrichment_jobs;
CREATE TABLE enrichment_provider_runs (
    receipt_id TEXT NOT NULL REFERENCES enrichment_jobs(receipt_id) ON DELETE CASCADE,
    provider TEXT NOT NULL REFERENCES enrichment_providers(id),
    chain TEXT NOT NULL CHECK(chain IN ('identity','metadata')),
    state TEXT NOT NULL CHECK(state IN ('found','absent','ambiguous','disabled','failed')),
    instance TEXT,
    finished_at INTEGER NOT NULL,
    PRIMARY KEY(receipt_id,provider,chain)
) WITHOUT ROWID;
INSERT INTO enrichment_provider_runs SELECT * FROM stage203_enrichment_provider_runs;
DROP TABLE stage203_enrichment_provider_runs;
ALTER TABLE listens DROP COLUMN review_distinct;
ALTER TABLE integrations DROP COLUMN details_retention_days;
-- +goose StatementBegin
CREATE TRIGGER trg_delete_orphan_releases
AFTER DELETE ON artist_releases
BEGIN
    DELETE FROM releases
    WHERE id = OLD.release_id
      AND NOT EXISTS (
          SELECT 1 FROM artist_releases WHERE release_id = OLD.release_id
      );
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_profile_owner_required BEFORE INSERT ON listening_profiles WHEN NEW.user_id IS NULL
BEGIN
    SELECT RAISE(ABORT,'Profile owner is required');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_profile_owner_immutable BEFORE UPDATE OF user_id ON listening_profiles
WHEN NEW.user_id IS NULL OR NEW.user_id IS NOT OLD.user_id
BEGIN
    SELECT RAISE(ABORT,'Profile owner cannot change');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_last_admin_delete BEFORE DELETE ON users
WHEN OLD.role='admin' AND OLD.status='active' AND (SELECT COUNT(*) FROM users WHERE role='admin' AND status='active')<=1
BEGIN
    SELECT RAISE(ABORT,'Last administrator is required');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_last_admin_demote BEFORE UPDATE OF role,status ON users
WHEN OLD.role='admin' AND OLD.status='active' AND (NEW.role<>'admin' OR NEW.status<>'active') AND (SELECT COUNT(*) FROM users WHERE role='admin' AND status='active')<=1
BEGIN
    SELECT RAISE(ABORT,'Last administrator is required');
END;
-- +goose StatementEnd
CREATE UNIQUE INDEX idx_ingest_external_key ON ingest_events(profile_id,source_instance_id,external_namespace,external_event_id) WHERE external_id_trusted=1;
CREATE UNIQUE INDEX idx_ingest_client_key ON ingest_events(profile_id,source_instance_id,operation,client_idempotency_key,item_ordinal) WHERE client_idempotency_key IS NOT NULL;
CREATE UNIQUE INDEX idx_ingest_file_key ON ingest_events(profile_id,source_instance_id,file_format,format_version,file_digest,item_ordinal) WHERE file_digest IS NOT NULL;
CREATE INDEX idx_ingest_event ON ingest_events(profile_id,event_id);
CREATE INDEX idx_ingest_occurrence ON ingest_events(occurrence_id) WHERE occurrence_id IS NOT NULL;
CREATE INDEX idx_ingest_recording ON ingest_events(recording_id) WHERE recording_id IS NOT NULL;
CREATE INDEX idx_ingest_profile_time ON ingest_events(profile_id,listened_at);
CREATE INDEX idx_ingest_observations_purge ON ingest_observations(closed_at,id) WHERE closed_at IS NOT NULL AND protected=0;
-- +goose StatementBegin
CREATE TRIGGER trg_ingest_observation_immutable BEFORE UPDATE ON ingest_observations
WHEN NEW.id IS NOT OLD.id OR NEW.profile_id IS NOT OLD.profile_id OR NEW.receipt_id IS NOT OLD.receipt_id
 OR NEW.schema_version IS NOT OLD.schema_version OR NEW.snapshot_digest IS NOT OLD.snapshot_digest
 OR NEW.digest_version IS NOT OLD.digest_version OR NEW.original_snapshot IS NOT OLD.original_snapshot OR NEW.received_at IS NOT OLD.received_at
BEGIN
    SELECT RAISE(ABORT,'Observed variants are immutable');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_ingest_snapshot_immutable BEFORE UPDATE ON ingest_events
WHEN NEW.receipt_id IS NOT OLD.receipt_id OR NEW.profile_id IS NOT OLD.profile_id
 OR NEW.source_instance_id IS NOT OLD.source_instance_id OR NEW.original_snapshot IS NOT OLD.original_snapshot
 OR NEW.schema_version IS NOT OLD.schema_version OR NEW.snapshot_digest IS NOT OLD.snapshot_digest OR NEW.digest_version IS NOT OLD.digest_version
BEGIN
    SELECT RAISE(ABORT,'Receipt identity and observed snapshot are immutable');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_identity_track_insert AFTER INSERT ON tracks
BEGIN
    SELECT RAISE(ABORT,'Occurrence ID already exists')
      WHERE EXISTS (SELECT 1 FROM occurrences WHERE id=NEW.id);
    INSERT INTO recordings (musicbrainz_id) VALUES (NEW.musicbrainz_id);
    INSERT INTO occurrences (id,recording_id,release_id,legacy_track_id)
      VALUES (NEW.id,last_insert_rowid(),NEW.release_id,NEW.id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_identity_track_update AFTER UPDATE OF release_id,musicbrainz_id ON tracks
BEGIN
    UPDATE occurrences SET release_id=NEW.release_id WHERE legacy_track_id=NEW.id;
    UPDATE recordings SET musicbrainz_id=NEW.musicbrainz_id, mbid_source='legacy_declared'
      WHERE id=(SELECT recording_id FROM occurrences WHERE legacy_track_id=NEW.id)
        AND NEW.musicbrainz_id IS NOT OLD.musicbrainz_id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_identity_track_delete AFTER DELETE ON tracks
BEGIN
    DELETE FROM occurrences WHERE legacy_track_id=OLD.id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_identity_recording_orphan AFTER DELETE ON occurrences
BEGIN
    DELETE FROM recordings WHERE id=OLD.recording_id
      AND NOT EXISTS (SELECT 1 FROM occurrences WHERE recording_id=OLD.recording_id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_identity_track_id_immutable BEFORE UPDATE ON tracks
WHEN NEW.id IS NOT OLD.id
BEGIN
    SELECT RAISE(ABORT,'Legacy track IDs are immutable');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_identity_event_id_immutable BEFORE UPDATE ON listens
WHEN NEW.event_id IS NOT OLD.event_id
BEGIN
    SELECT RAISE(ABORT,'Event IDs are immutable');
END;
-- +goose StatementEnd
-- Without the mode filter this index equals the former idx_ingest_queue, which is not recreated.
CREATE INDEX idx_ingest_active_queue ON ingest_events(state,next_attempt_at,received_at)
    WHERE closed_at IS NULL;
-- +goose StatementBegin
CREATE TRIGGER trg_ingest_revision_active_insert BEFORE INSERT ON ingest_revisions
WHEN NOT EXISTS (
    SELECT 1 FROM ingest_events
    WHERE profile_id=NEW.profile_id AND receipt_id=NEW.receipt_id
)
BEGIN
    SELECT RAISE(ABORT,'Receipt revision requires an active receipt');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_outbox_active_insert BEFORE INSERT ON outbox
WHEN NOT EXISTS (
    SELECT 1 FROM ingest_events
    WHERE profile_id=NEW.profile_id AND event_id=NEW.event_id AND state='accepted'
)
BEGIN
    SELECT RAISE(ABORT,'Outbox intent requires an accepted active receipt');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_identity_occurrence_insert BEFORE INSERT ON occurrences
WHEN (NEW.legacy_track_id IS NULL AND
      (NEW.release_id IS NOT NULL OR coalesce(length(trim(NEW.presented_title)),0)=0))
  OR (NEW.legacy_track_id IS NOT NULL AND NOT EXISTS (
      SELECT 1 FROM tracks WHERE id=NEW.legacy_track_id AND release_id=NEW.release_id))
BEGIN
    SELECT RAISE(ABORT,'Occurrence requires a matching track or a title without a release');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_identity_occurrence_bridge_update BEFORE UPDATE OF legacy_track_id,release_id ON occurrences
WHEN NEW.legacy_track_id IS NOT OLD.legacy_track_id
  OR (NEW.legacy_track_id IS NULL AND NEW.release_id IS NOT NULL)
BEGIN
    SELECT RAISE(ABORT,'Cannot change occurrence bridge or assign a release without a track');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_identity_listen_origin_insert BEFORE INSERT ON listens
WHEN NOT EXISTS (SELECT 1 FROM event_origins WHERE origin=NEW.origin)
BEGIN
    SELECT RAISE(ABORT,'Unregistered listen origin');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_identity_listen_origin_immutable BEFORE UPDATE OF origin ON listens
WHEN NEW.origin IS NOT OLD.origin
BEGIN
    SELECT RAISE(ABORT,'Listen origin is immutable');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_identity_track_recording_mbid BEFORE UPDATE OF musicbrainz_id ON tracks
WHEN NEW.musicbrainz_id IS NOT OLD.musicbrainz_id AND EXISTS (
    SELECT 1 FROM occurrences o JOIN recordings r ON r.id=o.recording_id
    WHERE o.legacy_track_id=NEW.id AND (r.mbid_source='validated' OR EXISTS (
        SELECT 1 FROM occurrences other WHERE other.recording_id=r.id AND other.id<>o.id))
)
BEGIN
    SELECT RAISE(ABORT,'Cannot change MBID of a shared or validated recording through a track');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_identity_listen_occurrence_guard BEFORE UPDATE OF track_id ON listens
WHEN NEW.track_id IS NOT OLD.track_id AND EXISTS (
    SELECT 1 FROM ingest_events WHERE profile_id=OLD.profile_id AND event_id=OLD.event_id)
BEGIN
    SELECT RAISE(ABORT,'Cannot move an occurrence-resolved listen');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_ingest_link_insert BEFORE INSERT ON ingest_events
WHEN NEW.state IN ('accepted','duplicate') AND (NEW.identity_status IS NOT 'resolved'
    OR NEW.occurrence_id IS NULL OR NEW.recording_id IS NULL OR NOT EXISTS (
    SELECT 1 FROM listens l JOIN occurrences o ON o.id=l.track_id
    WHERE (l.profile_id,l.event_id)=(NEW.profile_id,NEW.event_id)
      AND NEW.occurrence_id=l.track_id
      AND NEW.recording_id=o.recording_id))
BEGIN
    SELECT RAISE(ABORT,'Inconsistent resolved ingest link');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_ingest_link_update BEFORE UPDATE OF state,identity_status,profile_id,event_id,occurrence_id,recording_id ON ingest_events
WHEN NEW.state IN ('accepted','duplicate') AND (NEW.identity_status IS NOT 'resolved'
    OR (OLD.state NOT IN ('accepted','duplicate') AND (NEW.occurrence_id IS NULL OR NEW.recording_id IS NULL))
    OR NOT EXISTS (
    SELECT 1 FROM listens l LEFT JOIN occurrences o ON o.id=l.track_id
    WHERE (l.profile_id,l.event_id)=(NEW.profile_id,NEW.event_id)
      AND (NEW.occurrence_id IS NULL OR NEW.occurrence_id=l.track_id)
      AND (NEW.recording_id IS NULL OR NEW.recording_id=o.recording_id
           OR (o.id IS NULL AND NEW.occurrence_id IS NULL AND NEW.recording_id IS OLD.recording_id))))
BEGIN
    SELECT RAISE(ABORT,'Inconsistent resolved ingest link');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_ingest_resolution_version BEFORE UPDATE OF resolution_version,state,identity_status,duplicate_decision,event_id,occurrence_id,recording_id ON ingest_events
WHEN (NEW.resolution_version<OLD.resolution_version OR (
    NEW.resolution_version=OLD.resolution_version AND (OLD.state IN ('accepted','duplicate') OR NEW.state IN ('accepted','duplicate'))
    AND (NEW.state IS NOT OLD.state OR NEW.identity_status IS NOT OLD.identity_status
         OR NEW.duplicate_decision IS NOT OLD.duplicate_decision OR NEW.event_id IS NOT OLD.event_id
         OR (NEW.occurrence_id IS NOT NULL AND NEW.occurrence_id IS NOT OLD.occurrence_id)
         OR (NEW.recording_id IS NOT NULL AND NEW.recording_id IS NOT OLD.recording_id))))
BEGIN
    SELECT RAISE(ABORT,'Ingest decision requires a newer resolution version');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_occurrence_link_origin_insert BEFORE INSERT ON ingest_events
WHEN NEW.state='accepted' AND NOT EXISTS (
    SELECT 1 FROM listens l WHERE (l.profile_id,l.event_id)=(NEW.profile_id,NEW.event_id)
      AND l.origin=CASE
        WHEN NEW.source_type='listenbrainz' AND NEW.file_format IS NULL THEN 'listenbrainz_api'
        WHEN NEW.source_type='file' AND NEW.file_format='listenbrainz' THEN 'listenbrainz_import'
        WHEN NEW.source_type='file' AND NEW.file_format='koito' THEN 'native_import'
        WHEN NEW.source_type='file' AND NEW.file_format IN ('lastfm','spotify','maloja') THEN NEW.file_format||'_import'
      END)
BEGIN
    SELECT RAISE(ABORT,'Ingest link origin conflicts with its receipt source');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_occurrence_link_origin_update BEFORE UPDATE OF event_id,state ON ingest_events
WHEN NEW.state='accepted' AND NOT EXISTS (
    SELECT 1 FROM listens l WHERE (l.profile_id,l.event_id)=(NEW.profile_id,NEW.event_id)
      AND l.origin=CASE
        WHEN NEW.source_type='listenbrainz' AND NEW.file_format IS NULL THEN 'listenbrainz_api'
        WHEN NEW.source_type='file' AND NEW.file_format='listenbrainz' THEN 'listenbrainz_import'
        WHEN NEW.source_type='file' AND NEW.file_format='koito' THEN 'native_import'
        WHEN NEW.source_type='file' AND NEW.file_format IN ('lastfm','spotify','maloja') THEN NEW.file_format||'_import'
      END)
BEGIN
    SELECT RAISE(ABORT,'Ingest link origin conflicts with its receipt source');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_occurrence_linked_release_guard BEFORE UPDATE OF release_id ON occurrences
WHEN NEW.release_id IS NOT NULL AND NEW.release_id IS NOT OLD.release_id AND EXISTS (
    SELECT 1 FROM listens l JOIN ingest_events e ON (e.profile_id,e.event_id)=(l.profile_id,l.event_id)
    WHERE l.track_id=OLD.id)
BEGIN
    SELECT RAISE(ABORT,'Cannot move release of a linked occurrence');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_relay_destination_insert AFTER INSERT ON profile_relays
BEGIN
    INSERT INTO relay_destinations(profile_id) VALUES(NEW.profile_id)
    ON CONFLICT(profile_id) DO UPDATE SET config_version=config_version+1,
        pause_class=NULL, paused_until=NULL, backoff_count=0;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_relay_destination_update AFTER UPDATE ON profile_relays
WHEN tt_relay_canonical(OLD.url) IS NOT tt_relay_canonical(NEW.url) OR OLD.token IS NOT NEW.token
BEGIN
    UPDATE relay_destinations SET generation=generation+(tt_relay_canonical(OLD.url) IS NOT tt_relay_canonical(NEW.url)),
        open_count=CASE WHEN tt_relay_canonical(OLD.url) IS NOT tt_relay_canonical(NEW.url) THEN 0 ELSE open_count END,
        config_version=config_version+1, pause_class=NULL, paused_until=NULL, backoff_count=0
    WHERE profile_id=NEW.profile_id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_relay_destination_delete AFTER DELETE ON profile_relays
BEGIN
    UPDATE relay_destinations SET generation=generation+1,config_version=config_version+1,open_count=0,
        pause_class=NULL,paused_until=NULL,backoff_count=0 WHERE profile_id=OLD.profile_id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_relay_count_insert AFTER INSERT ON outbox
BEGIN
    UPDATE relay_destinations SET open_count=open_count+(NEW.format_version>0 AND NEW.state IN ('pending','retryable') AND NEW.destination_id='relay:'||NEW.profile_id AND NEW.relay_generation=generation)-0
      WHERE profile_id=NEW.profile_id AND (NEW.format_version>0 AND NEW.state IN ('pending','retryable') AND NEW.destination_id='relay:'||NEW.profile_id AND NEW.relay_generation=generation)<>0;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_relay_count_update AFTER UPDATE OF state,format_version,relay_generation ON outbox
BEGIN
    UPDATE relay_destinations SET open_count=open_count+(NEW.format_version>0 AND NEW.state IN ('pending','retryable') AND NEW.destination_id='relay:'||NEW.profile_id AND NEW.relay_generation=generation)-(OLD.format_version>0 AND OLD.state IN ('pending','retryable') AND OLD.destination_id='relay:'||OLD.profile_id AND OLD.relay_generation=generation)
      WHERE profile_id=NEW.profile_id AND (NEW.format_version>0 AND NEW.state IN ('pending','retryable') AND NEW.destination_id='relay:'||NEW.profile_id AND NEW.relay_generation=generation)<>(OLD.format_version>0 AND OLD.state IN ('pending','retryable') AND OLD.destination_id='relay:'||OLD.profile_id AND OLD.relay_generation=generation);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_relay_count_delete AFTER DELETE ON outbox
BEGIN
    UPDATE relay_destinations SET open_count=open_count+0-(OLD.format_version>0 AND OLD.state IN ('pending','retryable') AND OLD.destination_id='relay:'||OLD.profile_id AND OLD.relay_generation=generation)
      WHERE profile_id=OLD.profile_id AND 0<>(OLD.format_version>0 AND OLD.state IN ('pending','retryable') AND OLD.destination_id='relay:'||OLD.profile_id AND OLD.relay_generation=generation);
END;
-- +goose StatementEnd
CREATE INDEX idx_ingest_resolver_queue ON ingest_events(received_at,receipt_id)
    WHERE closed_at IS NULL AND parked_at IS NULL AND state IN ('received','retryable');
CREATE INDEX idx_ingest_parked ON ingest_events(profile_id,parked_at DESC,receipt_id DESC)
    WHERE parked_at IS NOT NULL;
-- +goose StatementBegin
CREATE TRIGGER trg_archive_artist_delete AFTER DELETE ON artists
BEGIN
    DELETE FROM archive_catalog WHERE kind='artists' AND local_id=OLD.id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_archive_release_delete AFTER DELETE ON releases
BEGIN
    DELETE FROM archive_catalog WHERE kind='releases' AND local_id=OLD.id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_identity_occurrence_recording_guard BEFORE UPDATE OF recording_id ON occurrences
WHEN NEW.recording_id IS NOT OLD.recording_id
  AND EXISTS (
    SELECT 1 FROM listens l JOIN ingest_events e ON (e.profile_id,e.event_id)=(l.profile_id,l.event_id)
    WHERE l.track_id=OLD.id)
  AND NOT EXISTS (
    SELECT 1 FROM recording_moves m WHERE m.occurrence_id=OLD.id AND (
      (m.stage=0 AND m.original_recording=OLD.recording_id AND m.merged_recording=NEW.recording_id)
      OR (m.stage=2 AND m.merged_recording=OLD.recording_id AND m.original_recording=NEW.recording_id)))
BEGIN
    SELECT RAISE(ABORT,'Cannot reassign a linked occurrence recording');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_recording_move_revisions AFTER UPDATE OF recording_id ON occurrences
WHEN NEW.recording_id IS NOT OLD.recording_id AND EXISTS (
    SELECT 1 FROM recording_moves m WHERE m.occurrence_id=NEW.id AND m.stage IN (0,2))
BEGIN
    INSERT INTO ingest_revisions(profile_id,receipt_id,resolution_version,author,decision,reason_codes,evidence,rule_version,created_at)
    SELECT e.profile_id,e.receipt_id,e.resolution_version+1,'catalog',e.duplicate_decision,
           '["recording_reconciled"]',json_object('before',OLD.recording_id,'after',NEW.recording_id),
           'recording-reconciliation-v1',unixepoch()
    FROM ingest_events e JOIN listens l ON (e.profile_id,e.event_id)=(l.profile_id,l.event_id)
    WHERE l.track_id=NEW.id AND e.state IN ('accepted','duplicate');

    UPDATE ingest_events SET recording_id=NEW.recording_id,resolution_version=resolution_version+1
    WHERE (profile_id,event_id) IN (SELECT profile_id,event_id FROM listens WHERE track_id=NEW.id)
      AND state IN ('accepted','duplicate');

    SELECT RAISE(ABORT,'Missing link revision') WHERE EXISTS (
        SELECT 1 FROM ingest_events e JOIN listens l ON (e.profile_id,e.event_id)=(l.profile_id,l.event_id)
        WHERE l.track_id=NEW.id AND e.state IN ('accepted','duplicate')
          AND NOT EXISTS (SELECT 1 FROM ingest_revisions r
              WHERE (r.profile_id,r.receipt_id,r.resolution_version)=(e.profile_id,e.receipt_id,e.resolution_version)));
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_listen_export_order AFTER INSERT ON listens
BEGIN
    INSERT INTO listen_export_order(event_id) VALUES (NEW.event_id);
END;
-- +goose StatementEnd
CREATE INDEX idx_ingest_health_received ON ingest_events(profile_id,received_at DESC,receipt_id DESC);
CREATE INDEX idx_ingest_health_decisions ON ingest_events(profile_id,coalesce(resolved_at,received_at) DESC,receipt_id DESC)
    WHERE duplicate_decision IS NOT NULL;
CREATE INDEX idx_ingest_health_review ON ingest_events(profile_id,received_at DESC,receipt_id DESC)
    WHERE state='pending_duplicate' AND closed_at IS NULL;
CREATE INDEX idx_ingest_source_receipt ON ingest_events(
    profile_id,source_instance_id,health_source,health_client,received_at DESC,receipt_id DESC
);
-- +goose StatementBegin
CREATE TRIGGER trg_ingest_source_admit AFTER INSERT ON ingest_events
BEGIN
    INSERT INTO ingest_source_summary(profile_id,source_instance_id,source,client,received_at,receipt_id)
    VALUES(NEW.profile_id,NEW.source_instance_id,NEW.health_source,NEW.health_client,NEW.received_at,NEW.receipt_id)
    ON CONFLICT(profile_id,source_instance_id,source,client) DO UPDATE
        SET received_at=excluded.received_at,receipt_id=excluded.receipt_id
        WHERE (excluded.received_at,excluded.receipt_id)>(ingest_source_summary.received_at,ingest_source_summary.receipt_id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_ingest_source_delete AFTER DELETE ON ingest_events
BEGIN
    DELETE FROM ingest_source_summary
    WHERE (profile_id,source_instance_id,source,client,receipt_id)=
        (OLD.profile_id,OLD.source_instance_id,OLD.health_source,OLD.health_client,OLD.receipt_id)
        AND NOT EXISTS (
            SELECT 1 FROM ingest_events
            WHERE (profile_id,source_instance_id,health_source,health_client)=
                (OLD.profile_id,OLD.source_instance_id,OLD.health_source,OLD.health_client)
        );
    UPDATE ingest_source_summary SET (received_at,receipt_id)=(
        SELECT received_at,receipt_id FROM ingest_events
        WHERE (profile_id,source_instance_id,health_source,health_client)=
            (OLD.profile_id,OLD.source_instance_id,OLD.health_source,OLD.health_client)
        ORDER BY received_at DESC,receipt_id DESC LIMIT 1
    )
    WHERE (profile_id,source_instance_id,source,client,receipt_id)=
        (OLD.profile_id,OLD.source_instance_id,OLD.health_source,OLD.health_client,OLD.receipt_id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_api_key_profile_immutable
BEFORE UPDATE OF profile_id ON api_keys
WHEN NEW.profile_id != OLD.profile_id
BEGIN
    SELECT RAISE(ABORT, 'API keys cannot be transferred between profiles');
END;
-- +goose StatementEnd
CREATE INDEX idx_ingest_inbox_edges ON ingest_events(profile_id,received_at,inbox_key,health_client,state,inbox_metadata);
CREATE INDEX idx_ingest_inbox_example ON ingest_events(profile_id,inbox_key,health_client,inbox_metadata,received_at DESC,receipt_id DESC)
    WHERE inbox_metadata IN (1,2);
-- +goose StatementBegin
CREATE TRIGGER trg_ingest_inbox_insert AFTER INSERT ON ingest_events
BEGIN
    INSERT INTO ingest_inbox_daily VALUES(NEW.profile_id,NEW.received_at/86400,NEW.inbox_key,NEW.health_client,NEW.state,NEW.inbox_metadata,1)
    ON CONFLICT(profile_id,day,key_id,client,state,metadata) DO UPDATE SET total=total+1;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_ingest_inbox_delete AFTER DELETE ON ingest_events
BEGIN
    UPDATE ingest_inbox_daily SET total=total-1
    WHERE (profile_id,day,key_id,client,state,metadata)=(OLD.profile_id,OLD.received_at/86400,OLD.inbox_key,OLD.health_client,OLD.state,OLD.inbox_metadata);
    DELETE FROM ingest_inbox_daily
    WHERE (profile_id,day,key_id,client,state,metadata)=(OLD.profile_id,OLD.received_at/86400,OLD.inbox_key,OLD.health_client,OLD.state,OLD.inbox_metadata) AND total=0;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_ingest_inbox_update AFTER UPDATE ON ingest_events
WHEN (OLD.profile_id,OLD.received_at/86400,OLD.inbox_key,OLD.health_client,OLD.state,OLD.inbox_metadata) IS NOT (NEW.profile_id,NEW.received_at/86400,NEW.inbox_key,NEW.health_client,NEW.state,NEW.inbox_metadata)
BEGIN
    UPDATE ingest_inbox_daily SET total=total-1
    WHERE (profile_id,day,key_id,client,state,metadata)=(OLD.profile_id,OLD.received_at/86400,OLD.inbox_key,OLD.health_client,OLD.state,OLD.inbox_metadata);
    DELETE FROM ingest_inbox_daily
    WHERE (profile_id,day,key_id,client,state,metadata)=(OLD.profile_id,OLD.received_at/86400,OLD.inbox_key,OLD.health_client,OLD.state,OLD.inbox_metadata) AND total=0;
    INSERT INTO ingest_inbox_daily VALUES(NEW.profile_id,NEW.received_at/86400,NEW.inbox_key,NEW.health_client,NEW.state,NEW.inbox_metadata,1)
    ON CONFLICT(profile_id,day,key_id,client,state,metadata) DO UPDATE SET total=total+1;
END;
-- +goose StatementEnd
CREATE INDEX idx_ingest_discard_queue ON ingest_events(profile_id,received_at,receipt_id)
WHERE event_id IS NULL AND state IN ('received','retryable','pending_identity','pending_duplicate','invalid');
-- +goose StatementBegin
CREATE TRIGGER trg_relay_draft_insert AFTER INSERT ON profile_relays
BEGIN
    INSERT INTO relay_destinations(profile_id,awaiting_approval) VALUES(NEW.profile_id,1)
    ON CONFLICT(profile_id) DO UPDATE SET awaiting_approval=1;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_relay_draft_change AFTER UPDATE ON profile_relays
WHEN tt_relay_canonical(OLD.url) IS NOT tt_relay_canonical(NEW.url) OR OLD.token IS NOT NEW.token
BEGIN
    UPDATE relay_destinations SET awaiting_approval=1,
        generation=generation+(tt_relay_canonical(OLD.url) IS tt_relay_canonical(NEW.url)),
        open_count=0 WHERE profile_id=NEW.profile_id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_relay_admission_generation AFTER INSERT ON ingest_events
WHEN NEW.source_type='listenbrainz' AND NEW.file_format IS NULL
BEGIN
    UPDATE ingest_events SET relay_admission_generation=(
        SELECT generation FROM relay_destinations d JOIN profile_relays r USING(profile_id)
        WHERE d.profile_id=NEW.profile_id AND d.awaiting_approval=0 AND r.url<>'' AND r.token<>'')
    WHERE receipt_id=NEW.receipt_id;
END;
-- +goose StatementEnd
CREATE INDEX idx_enrichment_pending ON enrichment_jobs(state,lease_until);
CREATE INDEX idx_enrichment_received_credit
    ON enrichment_received_artist_credits(profile_id,occurrence_id,name);
-- +goose StatementBegin
CREATE TRIGGER trg_enrichment_received_credit_insert AFTER INSERT ON ingest_events
WHEN NEW.state IN ('accepted','duplicate') AND NEW.occurrence_id IS NOT NULL
BEGIN
    INSERT INTO enrichment_received_artist_credits
    SELECT NEW.receipt_id,value,NEW.profile_id,NEW.occurrence_id
    FROM json_each(tt_received_artist_names(NEW.original_snapshot));
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_enrichment_received_credit_update AFTER UPDATE OF state,occurrence_id ON ingest_events
WHEN NEW.occurrence_id IS NOT OLD.occurrence_id
  OR (NEW.state IN ('accepted','duplicate')) <> (OLD.state IN ('accepted','duplicate'))
BEGIN
    DELETE FROM enrichment_received_artist_credits WHERE receipt_id=OLD.receipt_id;
    INSERT INTO enrichment_received_artist_credits
    SELECT NEW.receipt_id,value,NEW.profile_id,NEW.occurrence_id
    FROM json_each(tt_received_artist_names(NEW.original_snapshot))
    WHERE NEW.state IN ('accepted','duplicate') AND NEW.occurrence_id IS NOT NULL;
END;
-- +goose StatementEnd
CREATE INDEX idx_ingest_received_recording ON ingest_events(profile_id,recording_id)
    WHERE state IN ('accepted','duplicate') AND
    (coalesce(json_extract(original_snapshot,'$.recording_mbid'),'')<>'' OR coalesce(json_extract(original_snapshot,'$.mapped_recording_mbid'),'')<>'');
-- +goose StatementBegin
CREATE TRIGGER trg_metadata_scope_insert BEFORE INSERT ON metadata_values
BEGIN
    SELECT CASE WHEN NEW.recording_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM occurrences WHERE id=NEW.occurrence_id AND recording_id=NEW.recording_id
    ) THEN RAISE(ABORT,'Metadata recording does not match occurrence') END;
    SELECT CASE WHEN NEW.event_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM listens l JOIN occurrences o ON o.id=l.track_id
        WHERE l.event_id=NEW.event_id AND l.profile_id=NEW.profile_id AND (
            NEW.occurrence_id=o.id OR NEW.release_id=o.release_id
            OR EXISTS (SELECT 1 FROM artist_tracks WHERE track_id=o.id AND artist_id=NEW.artist_id)
            OR EXISTS (SELECT 1 FROM occurrence_credits WHERE occurrence_id=o.id AND artist_id=NEW.artist_id))
    ) THEN RAISE(ABORT,'Metadata event does not support entity and profile') END;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_metadata_scope_update BEFORE UPDATE ON metadata_values
WHEN NEW.profile_id IS NOT OLD.profile_id OR NEW.artist_id IS NOT OLD.artist_id
  OR NEW.release_id IS NOT OLD.release_id OR NEW.occurrence_id IS NOT OLD.occurrence_id
  OR NEW.event_id IS NOT OLD.event_id
  OR (NEW.recording_id IS NOT OLD.recording_id AND NOT EXISTS (
        SELECT 1 FROM occurrences WHERE id=NEW.occurrence_id AND recording_id=NEW.recording_id))
BEGIN
    SELECT RAISE(ABORT,'Metadata observation binding is immutable');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_metadata_recording_reconcile AFTER UPDATE OF recording_id ON occurrences
WHEN NEW.recording_id IS NOT OLD.recording_id
BEGIN
    UPDATE metadata_values SET recording_id=NEW.recording_id WHERE occurrence_id=NEW.id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_enrichment_enqueue AFTER UPDATE OF state ON ingest_events
WHEN NEW.state IN ('accepted','duplicate') AND OLD.state NOT IN ('accepted','duplicate')
     AND NEW.source_type='listenbrainz'
     AND EXISTS (SELECT 1 FROM enrichment_providers WHERE enabled=1 AND available=1 AND eligibility='configured')
BEGIN
    INSERT OR IGNORE INTO enrichment_jobs(receipt_id) VALUES(NEW.receipt_id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_descriptive_scope_insert BEFORE INSERT ON descriptive_metadata
BEGIN
    SELECT CASE WHEN NEW.occurrence_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM listens WHERE profile_id=NEW.profile_id AND track_id=NEW.occurrence_id
    ) THEN RAISE(ABORT,'Descriptive metadata has no supporting listen') END;
    SELECT CASE WHEN NEW.release_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM occurrences o INDEXED BY idx_occurrences_release
        CROSS JOIN listens l INDEXED BY idx_listens_profile_track
        WHERE o.release_id=NEW.release_id AND l.profile_id=NEW.profile_id AND l.track_id=o.id
    ) THEN RAISE(ABORT,'Descriptive metadata has no supporting listen') END;
    SELECT CASE WHEN NEW.artist_id IS NOT NULL
        AND NOT EXISTS (SELECT 1 FROM artist_tracks a CROSS JOIN listens l INDEXED BY idx_listens_profile_track
            WHERE a.artist_id=NEW.artist_id AND l.profile_id=NEW.profile_id AND l.track_id=a.track_id)
        AND NOT EXISTS (SELECT 1 FROM occurrence_credits c INDEXED BY idx_occurrence_credits_artist CROSS JOIN listens l INDEXED BY idx_listens_profile_track
            WHERE c.artist_id=NEW.artist_id AND l.profile_id=NEW.profile_id AND l.track_id=c.occurrence_id)
    THEN RAISE(ABORT,'Descriptive metadata has no supporting listen') END;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_descriptive_scope_update BEFORE UPDATE OF profile_id,artist_id,occurrence_id,release_id ON descriptive_metadata
BEGIN
    SELECT RAISE(ABORT,'Descriptive metadata binding is immutable');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_descriptive_listen_delete AFTER DELETE ON listens
BEGIN
    DELETE FROM metadata_retries WHERE profile_id=OLD.profile_id AND occurrence_id=OLD.track_id
      AND NOT EXISTS (SELECT 1 FROM listens WHERE profile_id=OLD.profile_id AND track_id=OLD.track_id);
    DELETE FROM descriptive_metadata WHERE profile_id=OLD.profile_id AND occurrence_id=OLD.track_id
      AND NOT EXISTS (SELECT 1 FROM listens WHERE profile_id=OLD.profile_id AND track_id=OLD.track_id);
    DELETE FROM descriptive_metadata WHERE profile_id=OLD.profile_id
      AND release_id=(SELECT release_id FROM occurrences WHERE id=OLD.track_id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=OLD.profile_id AND track_id>=OLD.track_id LIMIT 16) recent
        CROSS JOIN occurrences o WHERE o.id=recent.track_id AND o.release_id=descriptive_metadata.release_id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=OLD.profile_id LIMIT 16) recent
        CROSS JOIN occurrences o WHERE o.id=recent.track_id AND o.release_id=descriptive_metadata.release_id)
      AND NOT EXISTS (SELECT 1 FROM occurrences o INDEXED BY idx_occurrences_release CROSS JOIN listens l INDEXED BY idx_listens_profile_track
        WHERE o.release_id=descriptive_metadata.release_id AND l.profile_id=OLD.profile_id AND l.track_id=o.id);
    DELETE FROM descriptive_metadata WHERE profile_id=OLD.profile_id
      AND artist_id IN (SELECT artist_id FROM artist_tracks WHERE track_id=OLD.track_id UNION SELECT artist_id FROM occurrence_credits WHERE occurrence_id=OLD.track_id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=OLD.profile_id AND track_id>=OLD.track_id LIMIT 16) recent
        CROSS JOIN artist_tracks a WHERE a.artist_id=descriptive_metadata.artist_id AND a.track_id=recent.track_id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=OLD.profile_id LIMIT 16) recent
        CROSS JOIN artist_tracks a WHERE a.artist_id=descriptive_metadata.artist_id AND a.track_id=recent.track_id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=OLD.profile_id AND track_id>=OLD.track_id LIMIT 16) recent
        CROSS JOIN occurrence_credits c INDEXED BY sqlite_autoindex_occurrence_credits_1 WHERE c.occurrence_id=recent.track_id AND c.artist_id=descriptive_metadata.artist_id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=OLD.profile_id LIMIT 16) recent
        CROSS JOIN occurrence_credits c INDEXED BY sqlite_autoindex_occurrence_credits_1 WHERE c.occurrence_id=recent.track_id AND c.artist_id=descriptive_metadata.artist_id)
      AND NOT EXISTS (SELECT 1 FROM artist_tracks a CROSS JOIN listens l INDEXED BY idx_listens_profile_track
        WHERE a.artist_id=descriptive_metadata.artist_id AND l.profile_id=OLD.profile_id AND l.track_id=a.track_id)
      AND NOT EXISTS (SELECT 1 FROM occurrence_credits c INDEXED BY idx_occurrence_credits_artist CROSS JOIN listens l INDEXED BY idx_listens_profile_track
        WHERE c.artist_id=descriptive_metadata.artist_id AND l.profile_id=OLD.profile_id AND l.track_id=c.occurrence_id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_descriptive_occurrence_delete BEFORE DELETE ON occurrences
BEGIN
    DELETE FROM descriptive_metadata WHERE release_id=OLD.release_id
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=descriptive_metadata.profile_id AND track_id>=OLD.id AND track_id<>OLD.id LIMIT 16) recent
        CROSS JOIN occurrences o WHERE o.id=recent.track_id AND o.release_id=descriptive_metadata.release_id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=descriptive_metadata.profile_id AND track_id<>OLD.id LIMIT 16) recent
        CROSS JOIN occurrences o WHERE o.id=recent.track_id AND o.release_id=descriptive_metadata.release_id)
      AND NOT EXISTS (SELECT 1 FROM occurrences o INDEXED BY idx_occurrences_release CROSS JOIN listens l INDEXED BY idx_listens_profile_track
        WHERE o.release_id=descriptive_metadata.release_id AND o.id<>OLD.id AND l.profile_id=descriptive_metadata.profile_id AND l.track_id=o.id);
    DELETE FROM descriptive_metadata WHERE artist_id IN
      (SELECT artist_id FROM artist_tracks WHERE track_id=OLD.id UNION SELECT artist_id FROM occurrence_credits WHERE occurrence_id=OLD.id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=descriptive_metadata.profile_id AND track_id>=OLD.id AND track_id<>OLD.id LIMIT 16) recent
        CROSS JOIN artist_tracks a WHERE a.artist_id=descriptive_metadata.artist_id AND a.track_id=recent.track_id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=descriptive_metadata.profile_id AND track_id<>OLD.id LIMIT 16) recent
        CROSS JOIN artist_tracks a WHERE a.artist_id=descriptive_metadata.artist_id AND a.track_id=recent.track_id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=descriptive_metadata.profile_id AND track_id>=OLD.id AND track_id<>OLD.id LIMIT 16) recent
        CROSS JOIN occurrence_credits c INDEXED BY sqlite_autoindex_occurrence_credits_1 WHERE c.occurrence_id=recent.track_id AND c.artist_id=descriptive_metadata.artist_id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=descriptive_metadata.profile_id AND track_id<>OLD.id LIMIT 16) recent
        CROSS JOIN occurrence_credits c INDEXED BY sqlite_autoindex_occurrence_credits_1 WHERE c.occurrence_id=recent.track_id AND c.artist_id=descriptive_metadata.artist_id)
      AND NOT EXISTS (SELECT 1 FROM artist_tracks a CROSS JOIN listens l INDEXED BY idx_listens_profile_track
        WHERE a.artist_id=descriptive_metadata.artist_id AND a.track_id<>OLD.id AND l.profile_id=descriptive_metadata.profile_id AND l.track_id=a.track_id)
      AND NOT EXISTS (SELECT 1 FROM occurrence_credits c INDEXED BY idx_occurrence_credits_artist CROSS JOIN listens l INDEXED BY idx_listens_profile_track
        WHERE c.artist_id=descriptive_metadata.artist_id AND c.occurrence_id<>OLD.id AND l.profile_id=descriptive_metadata.profile_id AND l.track_id=c.occurrence_id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER trg_descriptive_track_delete BEFORE DELETE ON tracks
BEGIN
    DELETE FROM descriptive_metadata WHERE artist_id IN (SELECT artist_id FROM artist_tracks WHERE track_id=OLD.id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=descriptive_metadata.profile_id AND track_id>=OLD.id AND track_id<>OLD.id LIMIT 16) recent
        CROSS JOIN artist_tracks a WHERE a.artist_id=descriptive_metadata.artist_id AND a.track_id=recent.track_id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=descriptive_metadata.profile_id AND track_id<>OLD.id LIMIT 16) recent
        CROSS JOIN artist_tracks a WHERE a.artist_id=descriptive_metadata.artist_id AND a.track_id=recent.track_id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=descriptive_metadata.profile_id AND track_id>=OLD.id AND track_id<>OLD.id LIMIT 16) recent
        CROSS JOIN occurrence_credits c INDEXED BY sqlite_autoindex_occurrence_credits_1 WHERE c.occurrence_id=recent.track_id AND c.artist_id=descriptive_metadata.artist_id)
      AND NOT EXISTS (SELECT 1 FROM (SELECT track_id FROM listens WHERE profile_id=descriptive_metadata.profile_id AND track_id<>OLD.id LIMIT 16) recent
        CROSS JOIN occurrence_credits c INDEXED BY sqlite_autoindex_occurrence_credits_1 WHERE c.occurrence_id=recent.track_id AND c.artist_id=descriptive_metadata.artist_id)
      AND NOT EXISTS (SELECT 1 FROM artist_tracks a CROSS JOIN listens l INDEXED BY idx_listens_profile_track
        WHERE a.artist_id=descriptive_metadata.artist_id AND a.track_id<>OLD.id AND l.profile_id=descriptive_metadata.profile_id AND l.track_id=a.track_id)
      AND NOT EXISTS (SELECT 1 FROM occurrence_credits c INDEXED BY idx_occurrence_credits_artist CROSS JOIN listens l INDEXED BY idx_listens_profile_track
        WHERE c.artist_id=descriptive_metadata.artist_id AND c.occurrence_id<>OLD.id AND l.profile_id=descriptive_metadata.profile_id AND l.track_id=c.occurrence_id);
END;
-- +goose StatementEnd
-- Fail atomically if any rebuilt relationship is invalid.
CREATE TEMP TABLE migration203_check(value INTEGER CHECK(value=0));
INSERT INTO migration203_check SELECT count(*) FROM pragma_foreign_key_check;
DROP TABLE migration203_check;
-- +goose Down
CREATE TEMP TABLE cleanup203_downgrade_guard (restore_verified_backup INTEGER CHECK(restore_verified_backup=0));
INSERT INTO cleanup203_downgrade_guard VALUES (1);
