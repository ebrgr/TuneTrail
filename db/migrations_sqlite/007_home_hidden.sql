-- +goose Up
-- Home sections the profile owner hides from every viewer (ISSUE-359, decision-030).
-- Comma-separated section keys; empty means everything is shown.
ALTER TABLE listening_profiles ADD COLUMN home_hidden TEXT NOT NULL DEFAULT '';

-- +goose Down
SELECT * FROM restore_verified_backup_before_downgrade;
