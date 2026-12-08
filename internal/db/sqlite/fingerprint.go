package sqlite

import (
	"context"
	"fmt"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
)

// GetListeningFingerprint returns clock, recording and artist aggregates in one statement.
// Full-history evidence includes undated listens; only the selected period is date-clipped.
func (s *Sqlite) GetListeningFingerprint(ctx context.Context, tf db.Timeframe, includeDiscovery bool) (db.ListeningFingerprint, error) {
	var result db.ListeningFingerprint
	profile := db.ProfileID(ctx)
	if profile <= 0 {
		return result, fmt.Errorf("listening fingerprint: profile required")
	}
	from, to := db.TimeframeToTimeRange(tf)
	from = db.DatedListenFrom(from)
	// Explicit profile predicates keep SQLite from materializing the full scoped history for period reads.
	// Rewind already owns discovery counts; Home includes their full-history evidence in this statement.
	query := `WITH period_occurrences AS MATERIALIZED (
 SELECT track_id,COUNT(*) AS plays FROM main.listens WHERE profile_id=? AND listened_at BETWEEN ? AND ? GROUP BY track_id
 ), recordings AS (
 SELECT o.recording_id AS id,SUM(p.plays) AS plays FROM period_occurrences p JOIN occurrences o ON o.id=p.track_id GROUP BY o.recording_id
 ), artists AS (
 SELECT a.artist_id AS id,SUM(p.plays) AS credits FROM period_occurrences p JOIN ` + occurrenceArtistRelations + ` a ON a.track_id=p.track_id GROUP BY a.artist_id
 )`
	artistRows := `SELECT 1,id,credits,0 FROM artists`
	args := []any{profile, from.Unix(), to.Unix()}
	if includeDiscovery {
		query += `, first_listens AS MATERIALIZED (
 SELECT track_id,MIN(listened_at) AS first_listen FROM main.listens WHERE profile_id=? GROUP BY track_id
 ), first_artists AS MATERIALIZED (
 SELECT a.artist_id,MIN(l.first_listen) AS first_listen FROM first_listens l JOIN ` + occurrenceArtistRelations + ` a ON a.track_id=l.track_id GROUP BY a.artist_id
 )`
		artistRows = `SELECT 1,a.id,a.credits,CASE WHEN f.first_listen BETWEEN ? AND ? THEN 1 ELSE 0 END FROM artists a JOIN first_artists f ON f.artist_id=a.id`
		args = append(args, profile, from.Unix(), to.Unix())
	}
	// Stream original seconds without sorting or materializing the complete period in a temporary table.
	query += ` SELECT 0,id,plays,0 FROM recordings UNION ALL ` + artistRows + `
 UNION ALL SELECT 2,listened_at,1,0 FROM main.listens WHERE profile_id=? AND listened_at BETWEEN ? AND ?`
	args = append(args, profile, from.Unix(), to.Unix())
	rows, err := s.queryContext(ctx, query, args...)
	if err != nil {
		return result, fmt.Errorf("read listening fingerprint: %w", err)
	}
	defer rows.Close()
	loc := tf.Timezone
	if loc == nil {
		loc = time.UTC
	}
	days := make(map[time.Time]struct{})
	for rows.Next() {
		var kind, newArtist int
		var id, count int64
		if err := rows.Scan(&kind, &id, &count, &newArtist); err != nil {
			return result, fmt.Errorf("scan listening fingerprint: %w", err)
		}
		switch kind {
		case 0:
			result.Plays += count
			result.Recordings++
			result.RecordingSquares += float64(count) * float64(count)
		case 1:
			result.Artists++
			result.NewArtists += newArtist
			result.ArtistCredits += count
			result.TopArtistCredits = max(result.TopArtistCredits, count)
		case 2:
			at := time.Unix(id, 0).In(loc)
			days[db.CivilDayKey(at)] = struct{}{}
			result.Hours[at.Hour()] += count
			if result.FirstDated == 0 || id < result.FirstDated {
				result.FirstDated = id
			}
		}
	}
	if err := rows.Err(); err != nil {
		return result, fmt.Errorf("read listening fingerprint rows: %w", err)
	}
	result.ActiveDays = len(days)
	return result, nil
}
