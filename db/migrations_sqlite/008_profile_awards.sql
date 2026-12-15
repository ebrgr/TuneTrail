-- +goose Up
-- Permanent profile awards; catalog rules remain in code (ISSUE-303).
CREATE TABLE profile_achievements (
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    achievement_id TEXT NOT NULL,
    earned_at INTEGER NOT NULL,
    PRIMARY KEY (profile_id, achievement_id)
) WITHOUT ROWID;
CREATE TABLE profile_certifications (
    profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('track', 'album')),
    entity_id INTEGER NOT NULL,
    tier TEXT NOT NULL CHECK (tier IN ('gold', 'platinum', 'diamond')),
    plays_at_award INTEGER NOT NULL,
    earned_at INTEGER NOT NULL,
    PRIMARY KEY (profile_id, kind, entity_id, tier)
) WITHOUT ROWID;

-- +goose Down
SELECT * FROM restore_verified_backup_before_downgrade;
