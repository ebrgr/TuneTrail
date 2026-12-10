package sqlite

import (
	"context"
	"fmt"

	"github.com/ebrgr/TuneTrail/internal/db"
)

// GetSessionListens reads history rows next to a cursor, in the order of the history page
// (ISSUE-095). With newer it returns the rows strictly after the cursor, oldest first;
// otherwise it returns the cursor row and the older ones, newest first. No period filter
// applies, because a session may extend beyond the selected interval.
func (s *Sqlite) GetSessionListens(ctx context.Context, cursor db.SessionListen, newer bool, limit int) ([]db.SessionListen, error) {
	bound, compare, direction := "<=", "<=", "DESC"
	if newer {
		bound, compare, direction = ">=", ">", "ASC"
	}
	order := fmt.Sprintf(" ORDER BY l.listened_at %[1]s, l.track_id %[1]s, l.event_id %[1]s", direction)
	// The plain bound on listened_at lets SQLite seek the index. Durations are joined only
	// after LIMIT, for the rows that are returned.
	rows, err := s.queryContext(ctx, `
		SELECT l.event_id, l.track_id, l.listened_at, l.origin,
		       COALESCE(l.duration_played, t.duration, 0)
		FROM (SELECT * FROM listens l
		      WHERE l.listened_at `+bound+` ? AND (l.listened_at, l.track_id, l.event_id) `+compare+` (?, ?, ?)`+
		order+` LIMIT ?) l
		LEFT JOIN tracks t ON t.id = l.track_id`+order,
		cursor.ListenedAt, cursor.ListenedAt, cursor.TrackID, cursor.EventID, limit)
	if err != nil {
		return nil, fmt.Errorf("GetSessionListens: %w", err)
	}
	defer rows.Close()
	var result []db.SessionListen
	for rows.Next() {
		var r db.SessionListen
		if err := rows.Scan(&r.EventID, &r.TrackID, &r.ListenedAt, &r.Origin, &r.Duration); err != nil {
			return nil, fmt.Errorf("GetSessionListens: scan: %w", err)
		}
		result = append(result, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("GetSessionListens: %w", err)
	}
	return result, nil
}
