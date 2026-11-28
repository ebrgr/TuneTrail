-- +goose Up
-- ISSUE-193: literal metadata rules per profile and the result recorded for each corrected receipt.
-- The migration only adds objects; no existing table or row changes.

-- AUTOINCREMENT keeps the ID of a deleted rule from naming a later one, so (id, revision) in a recorded
-- result identifies one definition. A new rule starts inactive, so it can be previewed first.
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

-- Only a receipt that a rule changed has a row, holding only the changed text. received_used is set when
-- the corrected text would have lost an identification, so the catalog took the received text instead.
CREATE TABLE ingest_normalizations (
    receipt_id TEXT PRIMARY KEY REFERENCES ingest_events(receipt_id) ON DELETE CASCADE,
    result TEXT NOT NULL CHECK(json_valid(result) AND json_type(result)='object'),
    received_used INTEGER NOT NULL DEFAULT 0 CHECK(received_used IN (0,1))
) WITHOUT ROWID;

-- A retry reads the result recorded at admission, whatever happens to the rules afterwards.
-- +goose StatementBegin
CREATE TRIGGER trg_ingest_normalization_immutable BEFORE UPDATE OF receipt_id,result ON ingest_normalizations
BEGIN
    SELECT RAISE(ABORT,'recorded normalization is immutable');
END;
-- +goose StatementEnd

-- The existing triggers project the received artist names that carry identifiers. The catalog credits a
-- corrected receipt with the corrected name, so that name carries the same received evidence.
-- +goose StatementBegin
CREATE TRIGGER trg_enrichment_corrected_credit AFTER INSERT ON enrichment_received_artist_credits
BEGIN
    INSERT OR IGNORE INTO enrichment_received_artist_credits(receipt_id,name,profile_id,occurrence_id)
    SELECT NEW.receipt_id,c.value,NEW.profile_id,NEW.occurrence_id
    FROM ingest_normalizations n, json_each(n.result,'$.artists') c
    WHERE n.receipt_id=NEW.receipt_id AND n.received_used=0 AND c.key=NEW.name;
END;
-- +goose StatementEnd

-- +goose Down
CREATE TEMP TABLE rules193_downgrade_guard (restore_verified_backup INTEGER CHECK(restore_verified_backup=0));
INSERT INTO rules193_downgrade_guard VALUES (1);
