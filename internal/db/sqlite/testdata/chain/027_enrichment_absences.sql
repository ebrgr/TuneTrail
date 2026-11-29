-- +goose Up
-- Definitive empty answers are retained separately for each profile, entity and source.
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

-- +goose Down
CREATE TEMP TABLE enrichment_absences_downgrade_guard (restore_verified_backup INTEGER CHECK(restore_verified_backup=0));
INSERT INTO enrichment_absences_downgrade_guard VALUES (1);
