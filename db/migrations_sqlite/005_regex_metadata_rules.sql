-- +goose Up
-- ISSUE-137 (decision-024): metadata rules accept a regular expression operation. SQLite cannot change a
-- CHECK in place, so the table is rebuilt with the same rows, ids, revisions and id counter.
CREATE TABLE server_metadata_rules_new (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    position INTEGER NOT NULL,
    field TEXT NOT NULL CHECK(field IN ('title','artist','release')),
    operation TEXT NOT NULL CHECK(operation IN ('replace','prefix','suffix','regex')),
    pattern TEXT NOT NULL CHECK(length(pattern)>0),
    replacement TEXT NOT NULL DEFAULT '',
    client TEXT NOT NULL DEFAULT '',
    active INTEGER NOT NULL DEFAULT 0 CHECK(active IN (0,1)),
    revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0),
    -- A regex rule may have an empty replacement, which removes the match.
    CHECK(operation='regex' OR (operation='replace')=(replacement<>''))
);
INSERT INTO server_metadata_rules_new(id,position,field,operation,pattern,replacement,client,active,revision)
SELECT id,position,field,operation,pattern,replacement,client,active,revision FROM server_metadata_rules;

-- A deleted rule's id never names a later one: recorded normalizations may still cite it.
DELETE FROM sqlite_sequence WHERE name='server_metadata_rules_new';
INSERT INTO sqlite_sequence(name,seq)
SELECT 'server_metadata_rules_new', seq FROM sqlite_sequence WHERE name='server_metadata_rules';

DROP INDEX idx_server_metadata_rules_order;
DROP TABLE server_metadata_rules;
ALTER TABLE server_metadata_rules_new RENAME TO server_metadata_rules;
CREATE INDEX idx_server_metadata_rules_order ON server_metadata_rules(position,id);

-- +goose Down
SELECT * FROM restore_verified_backup_before_downgrade;
