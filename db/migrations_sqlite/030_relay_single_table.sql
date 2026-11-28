-- +goose Up
-- ISSUE-205: one table keeps the relay of a profile. url and token move from profile_relays into
-- relay_destinations, where NULL in both means that no relay is configured; the queue state of a profile
-- without a relay (removed relay, or only network exceptions) keeps existing as before. The five triggers
-- that only kept the two tables in step leave: SetProfileRelay now applies their transitions.
-- Refuse to continue if a configured relay has no queue state, instead of guessing whether it was approved.
CREATE TEMP TABLE stage205_assertion (
    relays_without_state INTEGER NOT NULL CONSTRAINT relay_destination_missing CHECK(relays_without_state=0)
);
INSERT INTO stage205_assertion
    SELECT count(*) FROM profile_relays WHERE profile_id NOT IN (SELECT profile_id FROM relay_destinations);
DROP TABLE stage205_assertion;
DROP TRIGGER trg_relay_destination_insert;
DROP TRIGGER trg_relay_destination_update;
DROP TRIGGER trg_relay_destination_delete;
DROP TRIGGER trg_relay_draft_insert;
DROP TRIGGER trg_relay_draft_change;
-- The admission trigger reads the relay. It and the triggers created after it on the same table are
-- dropped and recreated in their original order, which keeps the firing order.
DROP TRIGGER trg_relay_admission_generation;
DROP TRIGGER trg_enrichment_received_credit_insert;
DROP TRIGGER trg_enrichment_received_credit_update;
DROP TRIGGER trg_enrichment_enqueue;
ALTER TABLE relay_destinations ADD COLUMN url TEXT;
ALTER TABLE relay_destinations ADD COLUMN token TEXT CHECK((url IS NULL)=(token IS NULL));
-- Copied verbatim, empty strings included. A profile without a relay receives NULL in both columns.
UPDATE relay_destinations SET (url,token)=(
    SELECT url,token FROM profile_relays r WHERE r.profile_id=relay_destinations.profile_id);
DROP TABLE profile_relays;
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
-- Fail atomically if any relationship is invalid.
CREATE TEMP TABLE migration205_check(value INTEGER CHECK(value=0));
INSERT INTO migration205_check SELECT count(*) FROM pragma_foreign_key_check;
DROP TABLE migration205_check;

-- +goose Down
CREATE TEMP TABLE relay205_downgrade_guard (restore_verified_backup INTEGER CHECK(restore_verified_backup=0));
INSERT INTO relay205_downgrade_guard VALUES (1);
