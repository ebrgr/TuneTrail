-- +goose Up
-- ISSUE-270 (decision-023): metadata rules become server-wide. Administrators edit them in the server
-- configuration and they apply to every listening profile.
CREATE TABLE server_metadata_rules (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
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
CREATE INDEX idx_server_metadata_rules_order ON server_metadata_rules(position,id);

-- One rule per distinct definition. The first copy, in the order administrators' profiles first, then
-- profile and position, keeps its id and revision: recorded normalizations cite that pair. Only rules
-- an administrator had turned on stay on; every other rule arrives off, to be previewed first.
INSERT INTO server_metadata_rules(id,position,field,operation,pattern,replacement,client,active,revision)
SELECT id, row_number() OVER (ORDER BY non_admin,profile_id,position,id), field,operation,pattern,replacement,client,
       admin_active, revision
FROM (
    SELECT r.*,
           CASE WHEN u.role='admin' THEN 0 ELSE 1 END AS non_admin,
           row_number() OVER (PARTITION BY r.field,r.operation,r.pattern,r.replacement,r.client
                              ORDER BY CASE WHEN u.role='admin' THEN 0 ELSE 1 END,r.profile_id,r.position,r.id) AS copy,
           max(CASE WHEN u.role='admin' THEN r.active ELSE 0 END)
               OVER (PARTITION BY r.field,r.operation,r.pattern,r.replacement,r.client) AS admin_active
    FROM metadata_rules r
    JOIN listening_profiles p ON p.id=r.profile_id
    LEFT JOIN users u ON u.id=p.user_id
)
WHERE copy=1;

-- A deleted rule's id never names a later one: recorded normalizations may still cite it. Carry the
-- counter of the old table over when it is ahead of the ids copied above.
UPDATE sqlite_sequence SET seq=max(seq,(SELECT seq FROM sqlite_sequence WHERE name='metadata_rules'))
WHERE name='server_metadata_rules' AND EXISTS(SELECT 1 FROM sqlite_sequence WHERE name='metadata_rules');
INSERT INTO sqlite_sequence(name,seq)
SELECT 'server_metadata_rules', seq FROM sqlite_sequence WHERE name='metadata_rules'
AND NOT EXISTS(SELECT 1 FROM sqlite_sequence WHERE name='server_metadata_rules');

DROP INDEX idx_metadata_rules_order;
DROP TABLE metadata_rules;

-- +goose Down
SELECT * FROM restore_verified_backup_before_downgrade;
