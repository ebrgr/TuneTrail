package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
)

type historicalStatsKey struct {
	profile int32
	zone    string
	day     time.Time
}

type historicalStatsEntry struct {
	version, sequence int64
	value             db.HistoricalStats
	zone              *time.Location
}

type historicalStatsCache struct {
	mu      sync.Mutex
	entries map[historicalStatsKey]historicalStatsEntry
}

// newStatsStore keeps data_version on one read-only connection: its values are connection-local.
// This also catches deletes, duration edits and shared-catalog merges/splits without schema changes.
func newStatsStore(database *sql.DB, dsn string) (*Sqlite, error) {
	observer, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("statistics observer: %w", err), database.Close())
	}
	conn, err := observer.Conn(context.Background())
	if err != nil {
		return nil, errors.Join(fmt.Errorf("statistics connection: %w", err), observer.Close(), database.Close())
	}
	return &Sqlite{db: database, statsObserver: observer, statsConnection: conn, absenceKinds: defaultAbsenceKinds}, nil
}

// ReadHistoricalStats caches only completed historical reads. A changed database version
// discards the fill, so a concurrent write can never publish stale values under a new key.
func (s *Sqlite) ReadHistoricalStats(ctx context.Context, zone *time.Location, now time.Time) (db.HistoricalStats, error) {
	if zone == nil {
		zone = time.UTC
	}
	tf := db.Timeframe{Period: db.PeriodAllTime, Timezone: zone}
	read := func() (db.HistoricalStats, error) {
		return s.readHistoricalStats(ctx, tf, now)
	}
	if s.statsConnection == nil || db.ProfileID(ctx) <= 0 {
		return read()
	}
	key := historicalStatsKey{db.ProfileID(ctx), zone.String(), db.CivilDayKey(now.In(zone))}
	var version, sequence int64
	if err := s.statsConnection.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&version); err != nil {
		return db.HistoricalStats{}, fmt.Errorf("statistics version: %w", err)
	}
	var latest sql.NullInt64
	if err := s.queryRowContext(ctx, `SELECT COALESCE(MAX(export_sequence),0) FROM listens`).Scan(&sequence); err != nil {
		return db.HistoricalStats{}, fmt.Errorf("statistics sequence: %w", err)
	}
	if err := s.queryRowContext(ctx, `SELECT MAX(listened_at) FROM listens`).Scan(&latest); err != nil {
		return db.HistoricalStats{}, fmt.Errorf("statistics latest listen: %w", err)
	}
	// Equivalent IANA locations can be loaded into distinct pointers on each HTTP request.
	// Compare their rules as well as names, since FixedZone names need not be unique.
	// Future-dated events can enter the current interval without a write or a day change.
	cacheable := !latest.Valid || latest.Int64 <= now.Unix()
	s.statsCache.mu.Lock()
	entry, ok := s.statsCache.entries[key]
	s.statsCache.mu.Unlock()
	if ok && cacheable && entry.version == version && entry.sequence == sequence && reflect.DeepEqual(entry.zone, zone) {
		return entry.value, nil
	}
	value, err := read()
	if err != nil {
		return value, err
	}
	var after int64
	if err := s.statsConnection.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&after); err != nil {
		return db.HistoricalStats{}, fmt.Errorf("statistics version after read: %w", err)
	}
	if cacheable && version == after {
		s.statsCache.mu.Lock()
		defer s.statsCache.mu.Unlock()
		if s.statsCache.entries == nil {
			s.statsCache.entries = make(map[historicalStatsKey]historicalStatsEntry)
		}
		// Keep one timezone/day per profile; requests cannot grow the map with arbitrary zones.
		for old := range s.statsCache.entries {
			if old.profile == key.profile {
				delete(s.statsCache.entries, old)
			}
		}
		s.statsCache.entries[key] = historicalStatsEntry{version, sequence, value, zone}
	}
	return value, nil
}

// CountStatistics scans events once, then counts identities over heard occurrences.
// Artist credits are aggregated separately so collaborations cannot multiply plays.
func (s *Sqlite) CountStatistics(ctx context.Context, tf db.Timeframe) ([4]int64, error) {
	var counts [4]int64
	from, to := db.TimeframeToTimeRange(tf)
	err := s.queryRowContext(ctx, `WITH heard AS MATERIALIZED (
		SELECT track_id,COUNT(*) AS plays FROM listens WHERE listened_at BETWEEN ? AND ? GROUP BY track_id
	) SELECT COALESCE(SUM(h.plays),0),COUNT(DISTINCT o.recording_id),COUNT(DISTINCT o.release_id),
		(SELECT COUNT(DISTINCT a.artist_id) FROM heard h JOIN `+occurrenceArtistRelations+` a ON a.track_id=h.track_id)
	FROM heard h JOIN occurrences o ON o.id=h.track_id`, from.Unix(), to.Unix()).Scan(&counts[0], &counts[1], &counts[2], &counts[3])
	return counts, err
}

// readHistoricalStats reads facts only; the listening layer owns averages and ratios.
func (s *Sqlite) readHistoricalStats(ctx context.Context, tf db.Timeframe, now time.Time) (db.HistoricalStats, error) {
	var v db.HistoricalStats
	first, err := s.GetFirstListenUnix(ctx)
	switch {
	case errors.Is(err, db.ErrNotFound):
	case err != nil:
		return v, fmt.Errorf("historical first listen: %w", err)
	default:
		v.FirstUnix, v.HasFirst = first, true
	}
	resolved, _, err := db.ResolveDayCount(tf, now, v.FirstUnix, v.HasFirst)
	if err != nil {
		return v, err
	}
	counts, err := s.CountStatistics(ctx, resolved)
	if err != nil {
		return v, err
	}
	v.ListenCount, v.TrackCount, v.AlbumCount, v.ArtistCount = counts[0], counts[1], counts[2], counts[3]
	v.SecondsListened, err = s.CountTimeListened(ctx, resolved)
	if err != nil {
		return v, err
	}
	v.DaysActive, err = s.GetActiveDays(ctx, resolved)
	if err != nil {
		return v, err
	}
	v.LongestStreak, err = s.getLongestListenStreakAt(ctx, db.ListenActivityOpts{Timezone: tf.Timezone}, now)
	return v, err
}
