-- +goose Up
-- Consolidated schema (ISSUE-195): one step from Koito v2 (version 2), or from an empty database after
-- 001 and 002, to the TuneTrail schema. It replaces the migrations 003 to 033 of the development
-- versions, whose databases are refused at startup (decision-014); the replaced files remain in the Git
-- history and, as test data, in internal/db/sqlite/testdata/chain.
--
-- goose runs the file in one transaction with foreign keys enforced. Data is copied before the triggers
-- exist. The creation order of the objects is meaningful: it sets the order in which triggers of a table
-- fire, the order of cascades and how the query planner breaks ties between indexes.

-- Koito databases created before April 2026 reached version 2 without this index. The matching index on
-- listens is recreated with that table.
CREATE INDEX IF NOT EXISTS idx_artist_aliases_artist_id ON artist_aliases(artist_id);

-- Free the names of the two tables that are recreated. No other object of version 2 references them.
ALTER TABLE api_keys RENAME TO api_keys_v2;
ALTER TABLE listens RENAME TO listens_v2;

-- Accounts own profiles (one each). Existing accounts become active; the CHECK refuses an account
-- without a password.
ALTER TABLE users ADD COLUMN status TEXT NOT NULL DEFAULT 'active'
    CHECK (status IN ('active','pending') AND ((status='pending') = (length(password)=0)));

-- Profiles.
CREATE TABLE listening_profiles (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    slug TEXT NOT NULL UNIQUE CHECK (
        length(slug) BETWEEN 1 AND 64
        AND slug NOT GLOB '*[^a-z0-9-]*'
        AND substr(slug, 1, 1) != '-'
        AND substr(slug, -1, 1) != '-'
        AND slug NOT IN ('admin', 'apis', 'image', 'public', 'artist', 'album',
                         'track', 'chart', 'listens', 'rewind', 'theme-helper')
    ),
    display_name TEXT NOT NULL CHECK (length(trim(display_name)) > 0),
    avatar_image_id TEXT,
    avatar_icon TEXT,
    created_at INTEGER NOT NULL
, user_id INTEGER REFERENCES users(id) ON DELETE RESTRICT, require_login INTEGER NOT NULL DEFAULT 0 CHECK (require_login IN (0,1)), avatar_color TEXT
    CHECK (avatar_color IS NULL OR (length(avatar_color) = 7 AND avatar_color GLOB '#[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]')), ingest_review INTEGER NOT NULL DEFAULT 1 CHECK (ingest_review IN (0,1)));
-- One profile per account, with the account's ID. A single account takes the slug "default".
INSERT INTO listening_profiles (id, slug, display_name, created_at, user_id)
SELECT id, CASE WHEN (SELECT COUNT(*) FROM users) = 1 THEN 'default' ELSE 'user-' || id END,
       username, unixepoch(), id
FROM users;

CREATE TABLE legacy_relay_binding (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    profile_id INTEGER REFERENCES listening_profiles(id) ON DELETE SET NULL
);

CREATE TABLE integrations (
    id TEXT PRIMARY KEY NOT NULL CHECK(length(id)>0),
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    source_type TEXT NOT NULL CHECK(length(source_type)>0),
    display_name TEXT NOT NULL DEFAULT '',
    token_ref TEXT,
    revoked_at INTEGER,
    created_at INTEGER NOT NULL,
    diagnostic_enabled INTEGER NOT NULL DEFAULT 0 CHECK(diagnostic_enabled IN (0,1)),
    UNIQUE(profile_id,id)
);
CREATE UNIQUE INDEX idx_listening_profiles_user_id ON listening_profiles(user_id);

CREATE TABLE account_tokens (
    user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    token_hash BLOB NOT NULL CHECK (length(token_hash) = 32),
    purpose TEXT NOT NULL CHECK (purpose IN ('activation', 'reset')),
    expires_at INTEGER NOT NULL
);

-- Identity: recording, occurrence and the remaining structures.
CREATE TABLE recordings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    musicbrainz_id TEXT UNIQUE,
    mbid_source TEXT NOT NULL DEFAULT 'legacy_declared'
        CHECK(mbid_source IN ('legacy_declared','validated'))
);

CREATE TABLE occurrences (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    recording_id INTEGER NOT NULL REFERENCES recordings(id),
    release_id INTEGER REFERENCES releases(id) ON DELETE SET NULL,
    legacy_track_id INTEGER UNIQUE CHECK(legacy_track_id IS NULL OR legacy_track_id=id),
    track_mbid TEXT UNIQUE,
    disc_number INTEGER CHECK(disc_number>0),
    track_number INTEGER CHECK(track_number>0)
, presented_title TEXT);
-- Every Koito track keeps its ID as the occurrence ID. Recordings are numbered densely in track order
-- and take the identifier of their track. Both statements run before the triggers on tracks exist.
INSERT INTO recordings (id, musicbrainz_id)
SELECT row_number() OVER (ORDER BY id), musicbrainz_id FROM tracks;
INSERT INTO occurrences (id, recording_id, release_id, legacy_track_id)
SELECT id, row_number() OVER (ORDER BY id), release_id, id FROM tracks;
CREATE INDEX idx_occurrences_recording ON occurrences(recording_id);
CREATE INDEX idx_occurrences_release ON occurrences(release_id);

CREATE TABLE outbox (
    id TEXT PRIMARY KEY NOT NULL CHECK(length(id)>0),
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    destination_id TEXT NOT NULL,
    event_id TEXT NOT NULL CHECK(length(event_id)>0),
    operation TEXT NOT NULL CHECK(length(operation)>0),
    delivery_key TEXT NOT NULL CHECK(length(delivery_key)>0),
    state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','retryable','failed','sent','discarded')),
    created_at INTEGER NOT NULL,
    next_attempt_at INTEGER,
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK(attempt_count>=0),
    lease_owner TEXT,
    lease_until INTEGER,
    work_version INTEGER NOT NULL DEFAULT 0 CHECK(work_version>=0),
    closed_at INTEGER,
    result TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(result) AND json_type(result)='object'), format_version INTEGER NOT NULL DEFAULT 0 CHECK(format_version>=0), last_attempt_at INTEGER, relay_generation INTEGER NOT NULL DEFAULT 1 CHECK(relay_generation>0),
    UNIQUE(profile_id,id),
    FOREIGN KEY(profile_id,event_id) REFERENCES listens(profile_id,event_id) ON DELETE CASCADE,
    UNIQUE(profile_id,destination_id,event_id,operation),
    UNIQUE(profile_id,destination_id,delivery_key),
    FOREIGN KEY(profile_id,destination_id) REFERENCES integrations(profile_id,id) ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED,
    CHECK((lease_owner IS NULL)=(lease_until IS NULL)),
    CHECK((state IN ('sent','discarded'))=(closed_at IS NOT NULL))
);
CREATE INDEX idx_outbox_queue ON outbox(state,next_attempt_at,created_at) WHERE closed_at IS NULL;
CREATE INDEX idx_outbox_event ON outbox(profile_id,event_id);

CREATE TABLE occurrence_credits (
    occurrence_id INTEGER NOT NULL REFERENCES occurrences(id) ON DELETE CASCADE,
    position INTEGER NOT NULL CHECK(position>=0),
    name TEXT NOT NULL CHECK(length(name)>0),
    artist_id INTEGER REFERENCES artists(id) ON DELETE SET NULL,
    PRIMARY KEY(occurrence_id,position)
);
CREATE INDEX idx_occurrence_credits_artist ON occurrence_credits(artist_id);

CREATE TABLE relay_destinations (
    profile_id INTEGER PRIMARY KEY REFERENCES listening_profiles(id) ON DELETE CASCADE,
    generation INTEGER NOT NULL DEFAULT 1,
    config_version INTEGER NOT NULL DEFAULT 1,
    open_count INTEGER NOT NULL DEFAULT 0 CHECK(open_count BETWEEN 0 AND 100000),
    paused_until INTEGER,
    pause_class TEXT,
    backoff_count INTEGER NOT NULL DEFAULT 0 CHECK(backoff_count>=0),
    lease_owner TEXT,
    lease_until INTEGER,
    work_version INTEGER NOT NULL DEFAULT 0,
    last_claim_at INTEGER NOT NULL DEFAULT 0, awaiting_approval INTEGER NOT NULL DEFAULT 0 CHECK(awaiting_approval IN (0,1)), url TEXT, token TEXT CHECK((url IS NULL)=(token IS NULL)),
    CHECK((lease_owner IS NULL)=(lease_until IS NULL))
);

CREATE TABLE relay_allowlist (
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    host_port TEXT NOT NULL,
    cidr TEXT NOT NULL DEFAULT '',
    allow_http INTEGER NOT NULL CHECK(allow_http IN (0,1)),
    allow_private INTEGER NOT NULL CHECK(allow_private IN (0,1)),
    origin TEXT NOT NULL CHECK(origin IN ('manual','seeded')),
    CHECK(allow_http=1 OR (allow_private=1 AND cidr<>'')),
    CHECK((allow_private=1)=(cidr<>'')),
    PRIMARY KEY(profile_id,host_port,cidr,origin)
);
CREATE INDEX idx_outbox_relay_due ON outbox(profile_id,destination_id,relay_generation,next_attempt_at,id)
WHERE format_version>0 AND state IN ('pending','retryable');
CREATE INDEX idx_outbox_relay_capacity ON outbox(profile_id,destination_id,relay_generation,created_at,id)
WHERE format_version>0 AND state='failed' AND json_extract(result,'$.reason')='queue_capacity';

CREATE TABLE archive_identity (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    namespace TEXT NOT NULL UNIQUE
);
INSERT INTO archive_identity VALUES (1,lower(hex(randomblob(16))));

CREATE TABLE archive_catalog (
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    namespace TEXT NOT NULL,
    kind TEXT NOT NULL,
    source_id INTEGER NOT NULL,
    local_id INTEGER NOT NULL,
    trusted INTEGER NOT NULL CHECK(trusted IN (0,1)),
    PRIMARY KEY(profile_id,namespace,kind,source_id)
) WITHOUT ROWID;
CREATE INDEX idx_archive_catalog_trusted ON archive_catalog(namespace,kind,source_id) WHERE trusted=1;
CREATE INDEX idx_archive_catalog_local ON archive_catalog(kind,local_id);

CREATE TABLE archive_events (
    profile_id INTEGER NOT NULL,
    namespace TEXT NOT NULL,
    source_event_id TEXT NOT NULL,
    event_id TEXT NOT NULL,
    origin TEXT NOT NULL,
    provenance TEXT NOT NULL CHECK(json_valid(provenance)),
    PRIMARY KEY(profile_id,namespace,source_event_id),
    UNIQUE(profile_id,event_id),
    FOREIGN KEY(profile_id,event_id) REFERENCES listens(profile_id,event_id) ON DELETE CASCADE
);

CREATE TABLE recording_moves (
    source_track INTEGER NOT NULL,
    destination_track INTEGER NOT NULL,
    occurrence_id INTEGER NOT NULL REFERENCES occurrences(id) ON DELETE CASCADE,
    original_recording INTEGER NOT NULL,
    merged_recording INTEGER NOT NULL,
    stage INTEGER NOT NULL CHECK(stage IN (0,1,2)), expires_at INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(source_track,destination_track,occurrence_id)
);
CREATE INDEX idx_recording_moves_occurrence ON recording_moves(occurrence_id);
CREATE INDEX idx_recording_moves_expiry ON recording_moves(expires_at) WHERE stage=1;

CREATE TABLE ingest_source_summary (
    profile_id INTEGER NOT NULL,
    source_instance_id TEXT NOT NULL,
    source TEXT NOT NULL,
    client TEXT NOT NULL,
    received_at INTEGER NOT NULL,
    receipt_id TEXT NOT NULL,
    PRIMARY KEY(profile_id,source_instance_id,source,client),
    FOREIGN KEY(profile_id,source_instance_id) REFERENCES integrations(profile_id,id) ON DELETE CASCADE
) WITHOUT ROWID;
CREATE INDEX idx_ingest_source_summary_recent ON ingest_source_summary(profile_id,received_at DESC,receipt_id DESC);

-- API keys move under the profile. AUTOINCREMENT keeps the ID of a deleted key from returning.
CREATE TABLE "api_keys" (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    key TEXT NOT NULL UNIQUE,
    user_id INTEGER,
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    label TEXT NOT NULL DEFAULT ''
);
-- The subquery yields NULL for a key without an account, which NOT NULL refuses.
INSERT INTO api_keys (id, key, user_id, profile_id, created_at, label)
SELECT k.id, k.key, k.user_id, (SELECT id FROM listening_profiles WHERE user_id = k.user_id), k.created_at, k.label
FROM api_keys_v2 k ORDER BY k.id;
DROP TABLE api_keys_v2;
CREATE INDEX idx_api_keys_profile_id ON api_keys(profile_id);
CREATE INDEX idx_api_keys_user_id ON api_keys(user_id);

CREATE TABLE ingest_inbox_daily (
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    day INTEGER NOT NULL,
    key_id INTEGER NOT NULL,
    client TEXT NOT NULL,
    state TEXT NOT NULL,
    metadata INTEGER NOT NULL,
    total INTEGER NOT NULL CHECK(total>=0),
    PRIMARY KEY(profile_id,day,key_id,client,state,metadata)
) WITHOUT ROWID;

CREATE TABLE ingest_discards (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    receipt_id TEXT NOT NULL,
    actor_id INTEGER NOT NULL CHECK(actor_id > 0),
    discarded_at INTEGER NOT NULL,
    origin_state TEXT NOT NULL,
    park_reason TEXT,
    reason_codes TEXT NOT NULL CHECK(json_valid(reason_codes) AND json_type(reason_codes)='array')
);
CREATE INDEX idx_ingest_discard_receipt ON ingest_discards(profile_id,receipt_id,id DESC);
CREATE INDEX idx_ingest_discard_retention ON ingest_discards(profile_id,discarded_at,id);

CREATE TABLE metadata_values (
    id INTEGER PRIMARY KEY,
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    artist_id INTEGER REFERENCES artists(id) ON DELETE CASCADE,
    recording_id INTEGER REFERENCES recordings(id) ON DELETE CASCADE,
    release_id INTEGER REFERENCES releases(id) ON DELETE CASCADE,
    occurrence_id INTEGER REFERENCES occurrences(id) ON DELETE CASCADE,
    event_id TEXT NOT NULL REFERENCES listens(event_id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK(kind IN ('mbid','genre','tag','recording_year','release_date','artist_origin_country')),
    value TEXT NOT NULL CHECK(length(value)>0),
    instance TEXT NOT NULL CHECK(length(instance)>0),
    source TEXT NOT NULL CHECK(length(source)>0),
    observed_at TEXT NOT NULL CHECK(length(observed_at)>0),
    CHECK((artist_id IS NOT NULL)+(recording_id IS NOT NULL)+(release_id IS NOT NULL)=1),
    CHECK((recording_id IS NULL)=(occurrence_id IS NULL)),
    CHECK(kind NOT IN ('recording_year','release_date','artist_origin_country')
        OR (kind='recording_year' AND recording_id IS NOT NULL)
        OR (kind='release_date' AND release_id IS NOT NULL)
        OR (kind='artist_origin_country' AND artist_id IS NOT NULL))
);
CREATE UNIQUE INDEX idx_metadata_artist
    ON metadata_values(profile_id,artist_id,kind,instance,value,source,event_id) WHERE artist_id IS NOT NULL;
CREATE UNIQUE INDEX idx_metadata_recording
    ON metadata_values(profile_id,occurrence_id,kind,instance,value,source,event_id) WHERE recording_id IS NOT NULL;
CREATE INDEX idx_metadata_recording_read
    ON metadata_values(profile_id,recording_id,kind,instance,value) WHERE recording_id IS NOT NULL;
CREATE UNIQUE INDEX idx_metadata_release
    ON metadata_values(profile_id,release_id,kind,instance,value,source,event_id) WHERE release_id IS NOT NULL;
CREATE INDEX idx_metadata_artist_fk ON metadata_values(artist_id) WHERE artist_id IS NOT NULL;
CREATE INDEX idx_metadata_recording_fk ON metadata_values(recording_id) WHERE recording_id IS NOT NULL;
CREATE INDEX idx_metadata_release_fk ON metadata_values(release_id) WHERE release_id IS NOT NULL;
CREATE INDEX idx_metadata_occurrence_fk ON metadata_values(occurrence_id) WHERE occurrence_id IS NOT NULL;
CREATE INDEX idx_metadata_event_fk ON metadata_values(event_id);

CREATE TABLE enrichment_providers (
    id TEXT PRIMARY KEY CHECK(length(id)>0),
    enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0,1)),
    available INTEGER NOT NULL DEFAULT 0 CHECK(available IN (0,1)),
    priority INTEGER NOT NULL CHECK(priority>=0),
    identity INTEGER NOT NULL CHECK(identity IN (0,1)),
    metadata INTEGER NOT NULL CHECK(metadata IN (0,1)),
    eligibility TEXT NOT NULL CHECK(eligibility IN ('configured','profile-relay')),
    CHECK(identity+metadata>0)
) WITHOUT ROWID;
-- The engine inserts the rows of the other providers at startup.
INSERT INTO enrichment_providers(id,enabled,available,priority,identity,metadata,eligibility) VALUES
    ('navidrome-subsonic',1,0,100,1,0,'configured'),
    ('listenbrainz',1,1,200,1,0,'profile-relay');

CREATE TABLE metadata_sources (
    id INTEGER PRIMARY KEY,
    source TEXT NOT NULL CHECK(length(source)>0),
    instance TEXT NOT NULL CHECK(length(instance)>0),
    UNIQUE(source,instance)
);

CREATE TABLE metadata_retries (
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    occurrence_id INTEGER NOT NULL REFERENCES occurrences(id) ON DELETE CASCADE,
    source_id INTEGER NOT NULL REFERENCES metadata_sources(id),
    PRIMARY KEY(profile_id,occurrence_id,source_id)
) WITHOUT ROWID;

CREATE TABLE descriptive_metadata (
    id INTEGER PRIMARY KEY,
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    artist_id INTEGER REFERENCES artists(id) ON DELETE CASCADE,
    occurrence_id INTEGER REFERENCES occurrences(id) ON DELETE CASCADE,
    release_id INTEGER REFERENCES releases(id) ON DELETE CASCADE,
    source_id INTEGER NOT NULL REFERENCES metadata_sources(id),
    kind TEXT NOT NULL CHECK(kind IN ('genre','tag','recording_year','release_date','artist_origin_country','isrc','bpm','first_release_date','first_recording_date')),
    value TEXT NOT NULL CHECK(length(trim(value))>0),
    observed_at TEXT NOT NULL CHECK(length(observed_at)>0),
    CHECK((artist_id IS NOT NULL)+(occurrence_id IS NOT NULL)+(release_id IS NOT NULL)=1),
    CHECK(kind NOT IN ('recording_year','release_date','artist_origin_country','isrc','bpm','first_release_date','first_recording_date')
       OR (kind IN ('recording_year','isrc','bpm','first_recording_date') AND occurrence_id IS NOT NULL)
       OR (kind IN ('release_date','first_release_date') AND release_id IS NOT NULL)
       OR (kind='artist_origin_country' AND artist_id IS NOT NULL))
);
CREATE UNIQUE INDEX idx_descriptive_artist ON descriptive_metadata(profile_id,artist_id,kind,source_id,value) WHERE artist_id IS NOT NULL;
CREATE UNIQUE INDEX idx_descriptive_occurrence ON descriptive_metadata(profile_id,occurrence_id,kind,source_id,value) WHERE occurrence_id IS NOT NULL;
CREATE UNIQUE INDEX idx_descriptive_release ON descriptive_metadata(profile_id,release_id,kind,source_id,value) WHERE release_id IS NOT NULL;
CREATE INDEX idx_descriptive_artist_fk ON descriptive_metadata(artist_id) WHERE artist_id IS NOT NULL;
CREATE INDEX idx_descriptive_occurrence_fk ON descriptive_metadata(occurrence_id) WHERE occurrence_id IS NOT NULL;
CREATE INDEX idx_descriptive_release_fk ON descriptive_metadata(release_id) WHERE release_id IS NOT NULL;

CREATE TABLE enrichment_absences (
    id INTEGER PRIMARY KEY,
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    source_id INTEGER NOT NULL REFERENCES metadata_sources(id) ON DELETE CASCADE,
    occurrence_id INTEGER REFERENCES occurrences(id) ON DELETE CASCADE,
    release_id INTEGER REFERENCES releases(id) ON DELETE CASCADE,
    artist_id INTEGER REFERENCES artists(id) ON DELETE CASCADE,
    mbid BLOB CHECK(mbid IS NULL OR length(mbid)=16),
    group_mbid BLOB CHECK(group_mbid IS NULL OR length(group_mbid)=16),
    partial INTEGER NOT NULL DEFAULT 0 CHECK(partial IN (0,1)),
    CHECK((occurrence_id IS NOT NULL)+(release_id IS NOT NULL)+(artist_id IS NOT NULL)=1)
);
CREATE UNIQUE INDEX absence_occurrence ON enrichment_absences(profile_id,source_id,occurrence_id) WHERE occurrence_id IS NOT NULL;
CREATE UNIQUE INDEX absence_release ON enrichment_absences(profile_id,source_id,release_id) WHERE release_id IS NOT NULL;
CREATE UNIQUE INDEX absence_artist ON enrichment_absences(profile_id,source_id,artist_id) WHERE artist_id IS NOT NULL;
CREATE INDEX absence_profile_fk ON enrichment_absences(profile_id);
CREATE INDEX absence_occurrence_fk ON enrichment_absences(occurrence_id) WHERE occurrence_id IS NOT NULL;
CREATE INDEX absence_release_fk ON enrichment_absences(release_id) WHERE release_id IS NOT NULL;
CREATE INDEX absence_artist_fk ON enrichment_absences(artist_id) WHERE artist_id IS NOT NULL;
CREATE INDEX absence_source_fk ON enrichment_absences(source_id);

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
CREATE TRIGGER trg_occurrence_linked_release_guard BEFORE UPDATE OF release_id ON occurrences
WHEN NEW.release_id IS NOT NULL AND NEW.release_id IS NOT OLD.release_id AND EXISTS (
    SELECT 1 FROM listens l JOIN ingest_events e ON (e.profile_id,e.event_id)=(l.profile_id,l.event_id)
    WHERE l.track_id=OLD.id)
BEGIN
    SELECT RAISE(ABORT,'Cannot move release of a linked occurrence');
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
CREATE TRIGGER trg_api_key_profile_immutable
BEFORE UPDATE OF profile_id ON api_keys
WHEN NEW.profile_id != OLD.profile_id
BEGIN
    SELECT RAISE(ABORT, 'API keys cannot be transferred between profiles');
END;
-- +goose StatementEnd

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

-- Receipts. inbox_metadata returns $.cleared when the content of a receipt was cleared, so the daily
-- totals do not change with it (decision-015).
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
    listened_at INTEGER CHECK(listened_at IS NULL OR typeof(listened_at)='integer'),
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
    -- NULL in the three stored columns means "the schema default". An accepted receipt of the
    -- normal path stores none of them, and the columns below rebuild the values for every reader.
    stored_reason_codes TEXT CHECK(stored_reason_codes IS NULL OR
        (json_valid(stored_reason_codes) AND json_type(stored_reason_codes)='array')),
    stored_evidence TEXT CHECK(stored_evidence IS NULL OR
        (json_valid(stored_evidence) AND json_type(stored_evidence)='object')),
    stored_rule_version TEXT,
    reason_codes TEXT GENERATED ALWAYS AS (coalesce(stored_reason_codes,
        CASE WHEN state='accepted' THEN '["distinct_occurrence_event"]' ELSE '[]' END)) VIRTUAL,
    evidence TEXT GENERATED ALWAYS AS (coalesce(stored_evidence,
        CASE WHEN state='accepted' THEN json_object('precision',time_precision) ELSE '{}' END)) VIRTUAL,
    -- The default rule belongs to the default reason, so an explicit reason keeps its own rule, even none.
    rule_version TEXT GENERATED ALWAYS AS (coalesce(stored_rule_version,
        CASE WHEN state='accepted' AND stored_reason_codes IS NULL THEN 'occurrence-v1' END)) VIRTUAL,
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
    parked_at INTEGER,
    park_reason TEXT
    CHECK((parked_at IS NULL AND park_reason IS NULL) OR
          (parked_at IS NOT NULL AND park_reason IS NOT NULL
           AND state='retryable' AND lease_owner IS NULL AND lease_until IS NULL)),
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
        WHEN json_type(original_snapshot,'$.cleared') IS 'integer' THEN json_extract(original_snapshot,'$.cleared')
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
    CHECK(state!='invalid' OR (rule_version IS NOT NULL AND json_array_length(reason_codes)>0)));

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

CREATE TABLE enrichment_received_artist_credits (
    receipt_id TEXT NOT NULL REFERENCES ingest_events(receipt_id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    profile_id INTEGER NOT NULL,
    occurrence_id INTEGER NOT NULL,
    PRIMARY KEY(receipt_id,name)
) WITHOUT ROWID;

CREATE TABLE enrichment_jobs (
    receipt_id TEXT PRIMARY KEY REFERENCES ingest_events(receipt_id) ON DELETE CASCADE,
    state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','working','found','absent','ambiguous','disabled','failed')),
    lease TEXT,
    lease_until INTEGER,
    attempts INTEGER NOT NULL DEFAULT 0 CHECK(attempts>=0),
    instance TEXT,
    CHECK((lease IS NULL)=(lease_until IS NULL))
);

CREATE TABLE enrichment_provider_runs (
    receipt_id TEXT NOT NULL REFERENCES enrichment_jobs(receipt_id) ON DELETE CASCADE,
    provider TEXT NOT NULL REFERENCES enrichment_providers(id),
    chain TEXT NOT NULL CHECK(chain IN ('identity','metadata')),
    state TEXT NOT NULL CHECK(state IN ('found','absent','ambiguous','disabled','failed')),
    instance TEXT,
    finished_at INTEGER NOT NULL,
    PRIMARY KEY(receipt_id,provider,chain)
) WITHOUT ROWID;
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
-- The identity and the content of a receipt are immutable, with one exception (decision-015): a decided
-- receipt may have its content cleared once, keeping its state. Nothing clears content yet (ISSUE-225).
-- +goose StatementBegin
CREATE TRIGGER trg_ingest_snapshot_immutable BEFORE UPDATE ON ingest_events
WHEN NEW.receipt_id IS NOT OLD.receipt_id OR NEW.profile_id IS NOT OLD.profile_id
 OR NEW.source_instance_id IS NOT OLD.source_instance_id
 OR NEW.schema_version IS NOT OLD.schema_version OR NEW.snapshot_digest IS NOT OLD.snapshot_digest OR NEW.digest_version IS NOT OLD.digest_version
 OR (NEW.original_snapshot IS NOT OLD.original_snapshot AND NOT (
     OLD.state IN ('accepted','duplicate') AND NEW.state IS OLD.state
     AND json_type(OLD.original_snapshot,'$.cleared') IS NULL AND json_type(NEW.original_snapshot,'$.cleared') IS 'integer'))
BEGIN
    SELECT RAISE(ABORT,'Receipt identity and observed snapshot are immutable');
END;
-- +goose StatementEnd
CREATE INDEX idx_ingest_active_queue ON ingest_events(state,next_attempt_at,received_at)
    WHERE state NOT IN ('invalid','accepted','duplicate');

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
CREATE INDEX idx_ingest_resolver_queue ON ingest_events(received_at,receipt_id)
    WHERE parked_at IS NULL AND state IN ('received','retryable');
CREATE INDEX idx_ingest_parked ON ingest_events(profile_id,parked_at DESC,receipt_id DESC)
    WHERE parked_at IS NOT NULL;
CREATE INDEX idx_ingest_health_received ON ingest_events(profile_id,received_at DESC,receipt_id DESC);
CREATE INDEX idx_ingest_health_decisions ON ingest_events(profile_id,coalesce(resolved_at,received_at) DESC,receipt_id DESC)
    WHERE duplicate_decision IS NOT NULL;
CREATE INDEX idx_ingest_health_review ON ingest_events(profile_id,received_at DESC,receipt_id DESC)
    WHERE state='pending_duplicate';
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
CREATE INDEX idx_enrichment_pending ON enrichment_jobs(state,lease_until);
CREATE INDEX idx_enrichment_received_credit
    ON enrichment_received_artist_credits(profile_id,occurrence_id,name);
CREATE INDEX idx_ingest_received_recording ON ingest_events(profile_id,recording_id)
    WHERE state IN ('accepted','duplicate') AND
    (coalesce(json_extract(original_snapshot,'$.recording_mbid'),'')<>'' OR coalesce(json_extract(original_snapshot,'$.mapped_recording_mbid'),'')<>'');

-- +goose StatementBegin
CREATE TRIGGER trg_relay_admission_generation AFTER INSERT ON ingest_events
WHEN NEW.source_type='listenbrainz' AND NEW.file_format IS NULL
BEGIN
    UPDATE ingest_events SET relay_admission_generation=(
        SELECT generation FROM relay_destinations
        WHERE profile_id=NEW.profile_id AND awaiting_approval=0 AND url<>'' AND token<>'')
    WHERE receipt_id=NEW.receipt_id;
END;
-- +goose StatementEnd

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

-- +goose StatementBegin
CREATE TRIGGER trg_enrichment_enqueue AFTER UPDATE OF state ON ingest_events
WHEN NEW.state IN ('accepted','duplicate') AND OLD.state NOT IN ('accepted','duplicate')
     AND NEW.source_type='listenbrainz'
     AND EXISTS (SELECT 1 FROM enrichment_providers WHERE enabled=1 AND available=1 AND eligibility='configured')
BEGIN
    INSERT OR IGNORE INTO enrichment_jobs(receipt_id) VALUES(NEW.receipt_id);
END;
-- +goose StatementEnd

-- Listens keep their place in the creation order, after tables that reference them and are still empty.
-- Nothing references listens_v2, so dropping it with foreign keys enforced cascades into nothing.
CREATE TABLE "listens" (
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    track_id INTEGER NOT NULL REFERENCES occurrences(id) ON DELETE CASCADE,
    listened_at INTEGER NOT NULL,
    user_id INTEGER,
    client TEXT NOT NULL DEFAULT '',
    event_id TEXT NOT NULL UNIQUE DEFAULT (lower(hex(randomblob(16)))) CHECK(length(event_id)>0),
    origin TEXT NOT NULL DEFAULT 'legacy' CHECK (origin IN ('legacy','listenbrainz_api','listenbrainz_import',
        'lastfm_import','spotify_import','maloja_import','native_import','archive_restore','manual')),
    duration_played INTEGER
        CHECK (duration_played IS NULL OR (typeof(duration_played) = 'integer' AND duration_played >= 0)),
    export_sequence INTEGER PRIMARY KEY AUTOINCREMENT,
    UNIQUE(profile_id,event_id)
);
-- Each listen gets a random event ID (the default), the origin 'legacy' (the default) and an export
-- sequence that follows the order of the Koito rows. The IDs of the track stay the same.
INSERT INTO listens (profile_id, track_id, listened_at, user_id, client, export_sequence)
SELECT (SELECT id FROM listening_profiles WHERE user_id = l.user_id), l.track_id, l.listened_at, l.user_id, l.client,
       row_number() OVER (ORDER BY l.rowid)
FROM listens_v2 l ORDER BY l.rowid;
DROP TABLE listens_v2;
CREATE INDEX idx_listens_profile_listened_at ON listens(profile_id,listened_at);
CREATE INDEX idx_listens_listened_at ON listens(listened_at);
CREATE INDEX idx_listens_track_id ON listens(track_id);
CREATE INDEX idx_listens_track_id_listened_at ON listens(track_id,listened_at);
CREATE INDEX idx_listens_user_id ON listens(user_id);
CREATE INDEX idx_listens_event_cursor ON listens(profile_id,listened_at,event_id);
CREATE INDEX idx_listens_profile_track ON listens(profile_id,track_id);

-- +goose StatementBegin
CREATE TRIGGER trg_identity_event_id_immutable BEFORE UPDATE ON listens
WHEN NEW.event_id IS NOT OLD.event_id
BEGIN
    SELECT RAISE(ABORT,'Event IDs are immutable');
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
CREATE TRIGGER trg_identity_listen_occurrence_guard BEFORE UPDATE OF track_id ON listens
WHEN NEW.track_id IS NOT OLD.track_id AND EXISTS (
    SELECT 1 FROM ingest_events WHERE profile_id=OLD.profile_id AND event_id=OLD.event_id)
BEGIN
    SELECT RAISE(ABORT,'Cannot move an occurrence-resolved listen');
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

CREATE TABLE metadata_rules (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    field TEXT NOT NULL CHECK(field IN ('title','artist','release')),
    operation TEXT NOT NULL CHECK(operation IN ('replace','prefix','suffix')),
    pattern TEXT NOT NULL CHECK(length(pattern)>0),
    replacement TEXT NOT NULL DEFAULT '',
    client TEXT NOT NULL DEFAULT '',
    active INTEGER NOT NULL DEFAULT 0 CHECK(active IN (0,1)),
    revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0),
    CHECK((operation='replace')=(replacement<>''))
);
CREATE INDEX idx_metadata_rules_order ON metadata_rules(profile_id,position,id);

CREATE TABLE ingest_normalizations (
    receipt_id TEXT PRIMARY KEY REFERENCES ingest_events(receipt_id) ON DELETE CASCADE,
    result TEXT NOT NULL CHECK(json_valid(result) AND json_type(result)='object'),
    received_used INTEGER NOT NULL DEFAULT 0 CHECK(received_used IN (0,1))
) WITHOUT ROWID;

-- +goose StatementBegin
CREATE TRIGGER trg_ingest_normalization_immutable BEFORE UPDATE OF receipt_id,result ON ingest_normalizations
BEGIN
    SELECT RAISE(ABORT,'recorded normalization is immutable');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER trg_enrichment_corrected_credit AFTER INSERT ON enrichment_received_artist_credits
BEGIN
    INSERT OR IGNORE INTO enrichment_received_artist_credits(receipt_id,name,profile_id,occurrence_id)
    SELECT NEW.receipt_id,c.value,NEW.profile_id,NEW.occurrence_id
    FROM ingest_normalizations n, json_each(n.result,'$.artists') c
    WHERE n.receipt_id=NEW.receipt_id AND n.received_used=0 AND c.key=NEW.name;
END;
-- +goose StatementEnd

CREATE TABLE identity_absences (
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    source_id INTEGER NOT NULL REFERENCES metadata_sources(id) ON DELETE CASCADE,
    occurrence_id INTEGER NOT NULL REFERENCES occurrences(id) ON DELETE CASCADE,
    fingerprint BLOB NOT NULL CHECK(length(fingerprint)=32),
    fingerprint_version INTEGER NOT NULL CHECK(fingerprint_version>0),
    PRIMARY KEY(profile_id,source_id,occurrence_id)
) WITHOUT ROWID;
CREATE INDEX identity_absences_occurrence_fk ON identity_absences(occurrence_id);
CREATE INDEX identity_absences_source_fk ON identity_absences(source_id);

-- Marks the database as built by this file. Development databases stopped at version 3 have the same
-- version history without it (ISSUE-195). Future migrations keep the mark.
PRAGMA application_id = 1414812465;

-- +goose Down
-- Restoring a verified backup is the only supported downgrade.
CREATE TEMP TABLE consolidated_downgrade_guard (restore_verified_backup INTEGER CHECK(restore_verified_backup=0));
INSERT INTO consolidated_downgrade_guard VALUES (1);
