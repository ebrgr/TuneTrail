-- +goose Up
-- Definitive identity misses are scoped to the profile, occurrence, source and lookup evidence.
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

-- +goose Down
CREATE TEMP TABLE identity_absences_downgrade_guard (restore_verified_backup INTEGER CHECK(restore_verified_backup=0));
INSERT INTO identity_absences_downgrade_guard VALUES (1);
