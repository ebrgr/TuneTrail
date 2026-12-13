-- +goose Up
-- Preferences outlive catalog identities and listening history (ISSUE-310).
CREATE TABLE recording_feedback (
 profile_id INTEGER NOT NULL REFERENCES listening_profiles(id) ON DELETE CASCADE,
 recording_mbid TEXT NOT NULL DEFAULT '',
 recording_msid TEXT NOT NULL DEFAULT '',
 score INTEGER NOT NULL CHECK(score IN (-1,1)),
 created_at INTEGER NOT NULL,
 CHECK((recording_mbid<>'' AND recording_msid='') OR (recording_mbid='' AND recording_msid<>'')),
 CHECK(recording_mbid='' OR (length(recording_mbid)=36 AND recording_mbid=lower(recording_mbid))),
 CHECK(recording_msid='' OR (length(recording_msid)=36 AND recording_msid=lower(recording_msid))),
 PRIMARY KEY(profile_id,recording_mbid,recording_msid)
) WITHOUT ROWID;
CREATE INDEX idx_recording_feedback_recent ON recording_feedback(profile_id,created_at DESC,recording_mbid,recording_msid);
CREATE INDEX idx_recording_feedback_score ON recording_feedback(profile_id,score,created_at DESC,recording_mbid,recording_msid);

-- +goose Down
SELECT * FROM restore_verified_backup_before_downgrade;
