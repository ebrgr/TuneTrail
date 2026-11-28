-- +goose Up
-- ISSUE-206: three small simplifications. The review setting becomes a column of the profile, the fixed set
-- of listen origins becomes a CHECK, and the export sequence becomes the row key of listens.
-- Dropping listens with foreign keys enforced would cascade into receipts, deliveries, restore data and
-- metadata, so migrateDatabaseToVersion turns enforcement off around this transaction. Refuse to run
-- otherwise, and refuse data that the new layout cannot hold; the transaction rolls back.
CREATE TEMP TABLE stage206_assertion (
    unsafe_rebuild INTEGER NOT NULL CONSTRAINT listens_rebuild_requires_foreign_keys_off CHECK(unsafe_rebuild=0),
    unordered_listens INTEGER NOT NULL CONSTRAINT listen_export_sequence_missing CHECK(unordered_listens=0),
    unknown_origins INTEGER NOT NULL CONSTRAINT listen_origin_unknown CHECK(unknown_origins=0)
);
INSERT INTO stage206_assertion VALUES (
    (SELECT foreign_keys FROM pragma_foreign_keys) AND EXISTS (SELECT 1 FROM listens),
    (SELECT count(*) FROM listens WHERE event_id NOT IN (SELECT event_id FROM listen_export_order)),
    (SELECT count(*) FROM event_origins WHERE origin NOT IN ('legacy','listenbrainz_api','listenbrainz_import',
        'lastfm_import','spotify_import','maloja_import','native_import','archive_restore','manual'))
);
DROP TABLE stage206_assertion;
-- A profile without a row had duplicate review on, which is the column default.
ALTER TABLE listening_profiles ADD COLUMN ingest_review INTEGER NOT NULL DEFAULT 1 CHECK (ingest_review IN (0,1));
UPDATE listening_profiles SET ingest_review=(SELECT review FROM profile_ingest_review r WHERE r.profile_id=listening_profiles.id)
    WHERE id IN (SELECT profile_id FROM profile_ingest_review);
DROP TABLE profile_ingest_review;
-- AUTOINCREMENT never hands out a number twice, even after the newest listen is deleted. export_sequence is
-- also the rowid, so it is stored once and VACUUM cannot renumber it.
CREATE TABLE listens_new (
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
-- The sequence values are copied as they are, so an export boundary means the same before and after.
INSERT INTO listens_new (profile_id,track_id,listened_at,user_id,client,event_id,origin,duration_played,export_sequence)
SELECT l.profile_id,l.track_id,l.listened_at,l.user_id,l.client,l.event_id,l.origin,l.duration_played,x.sequence
FROM listen_export_order x JOIN listens l ON l.event_id=x.event_id ORDER BY x.sequence;
-- The highest number ever handed out may belong to a deleted listen, so it comes from the old counter.
CREATE TEMP TABLE stage206_sequence AS SELECT seq FROM sqlite_sequence WHERE name='listen_export_order';
-- Dropping listens also drops its triggers, including the two that leave for good.
DROP TABLE listens;
DROP TABLE listen_export_order;
DROP TABLE event_origins;
-- Triggers of other tables and the foreign keys that name listens must keep their text.
PRAGMA legacy_alter_table=ON;
ALTER TABLE listens_new RENAME TO listens;
PRAGMA legacy_alter_table=OFF;
UPDATE sqlite_sequence SET seq=max(seq,coalesce((SELECT seq FROM stage206_sequence),0)) WHERE name='listens';
INSERT INTO sqlite_sequence(name,seq) SELECT 'listens',seq FROM stage206_sequence
    WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name='listens');
DROP TABLE stage206_sequence;
-- The indexes and the remaining triggers return in their original order, which keeps the firing order.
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
-- Fail atomically if a listen was lost or any relationship is invalid.
CREATE TEMP TABLE migration206_check(value INTEGER CHECK(value=0));
INSERT INTO migration206_check SELECT count(*) FROM pragma_foreign_key_check;
DROP TABLE migration206_check;

-- +goose Down
CREATE TEMP TABLE simplification206_downgrade_guard (restore_verified_backup INTEGER CHECK(restore_verified_backup=0));
INSERT INTO simplification206_downgrade_guard VALUES (1);
