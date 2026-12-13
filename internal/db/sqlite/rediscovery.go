package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/imageurl"
	"github.com/ebrgr/TuneTrail/internal/logger"
	"github.com/ebrgr/TuneTrail/internal/models"
)

// rediscoveryPool is the number of candidates a scan keeps: more than the five shown, so that
// a suggestion heard again can be replaced before the next scan.
const rediscoveryPool = 15

// rediscoveryScanQuery applies the fixed rule of ten dated plays (ISSUE-301). It walks the whole
// dated history of one profile, so it never runs inside a request. It sums per occurrence first and then per recording, and takes MAX over every dated
// play so that a recording heard again in another edition is not suggested.
const rediscoveryScanQuery = `
	WITH per_occurrence AS MATERIALIZED (
		SELECT track_id, COUNT(*) AS plays, MAX(listened_at) AS last_at
		FROM listens WHERE listened_at BETWEEN ? AND ?
		GROUP BY track_id
	)
	SELECT MIN(o.id)
	FROM per_occurrence p JOIN occurrences o ON o.id = p.track_id
	GROUP BY o.recording_id
	HAVING SUM(p.plays) >= 10 AND MAX(p.last_at) < ?
	ORDER BY SUM(p.plays) DESC, MAX(p.last_at), o.recording_id
	LIMIT ?`

// scanRediscovery returns one heard occurrence per candidate recording, best first.
func (s *Sqlite) scanRediscovery(ctx context.Context, cutoff, now time.Time) ([]int32, error) {
	rows, err := s.queryContext(ctx, rediscoveryScanQuery, db.DatedListenStart, now.Unix(), cutoff.Unix(), rediscoveryPool)
	if err != nil {
		return nil, fmt.Errorf("scan rediscovery: %w", err)
	}
	defer rows.Close()
	var ids []int32
	for rows.Next() {
		var id int32
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan rediscovery: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// rediscoveryCheckQuery re-reads only the candidate recordings, resolving each through its
// current recording so that merges and splits made after the scan are honored.
//
// The candidates are the most played recordings, so reading each of their rows does not fit the
// request budget. Plays are counted from the (profile_id, track_id) index alone, minus the undated
// ones; "heard since the cutoff" and the last date are seeks in (track_id, listened_at). A listen
// dated in the future therefore counts as heard. The hints name existing indexes (ISSUE-301). A
// hint cannot apply to the scoping CTE, so this query runs unscoped on the pool and every read of
// listens filters the profile explicitly.
func rediscoveryCheckQuery(profile int32, candidates []int32, cutoff time.Time) (string, []any) {
	args := make([]any, 0, len(candidates)+10)
	for _, id := range candidates {
		args = append(args, id)
	}
	args = append(args, cutoff.Unix(), profile,
		profile, db.DatedListenStart, profile,
		db.DatedListenStart, cutoff.Unix(), profile,
		rediscoveryShown)
	return `
	WITH wanted AS MATERIALIZED (
		SELECT DISTINCT recording_id FROM occurrences WHERE id IN (?` + strings.Repeat(",?", len(candidates)-1) + `)
	), forgotten AS MATERIALIZED (
		SELECT w.recording_id FROM wanted w WHERE NOT EXISTS (
			SELECT 1 FROM occurrences o CROSS JOIN listens l INDEXED BY idx_listens_track_id_listened_at
			WHERE o.recording_id = w.recording_id AND l.track_id = o.id AND l.listened_at >= ? AND l.profile_id = ?)
	), editions AS MATERIALIZED (
		SELECT f.recording_id, o.id,
			(SELECT COUNT(*) FROM listens l INDEXED BY idx_listens_profile_track
				WHERE l.profile_id = ? AND l.track_id = o.id)
			- (SELECT COUNT(*) FROM listens l INDEXED BY idx_listens_track_id_listened_at
				WHERE l.track_id = o.id AND l.listened_at < ? AND l.profile_id = ?) AS plays,
			(SELECT l.listened_at FROM listens l INDEXED BY idx_listens_track_id_listened_at
				WHERE l.track_id = o.id AND l.listened_at >= ? AND l.listened_at < ? AND l.profile_id = ?
				ORDER BY l.listened_at DESC LIMIT 1) AS last_at
		FROM forgotten f CROSS JOIN occurrences o ON o.recording_id = f.recording_id
	)
	SELECT MIN(id) FILTER (WHERE last_at IS NOT NULL), SUM(plays), MAX(last_at)
	FROM editions
	GROUP BY recording_id
	HAVING SUM(plays) >= 10
	ORDER BY SUM(plays) DESC, MAX(last_at), recording_id
	LIMIT ?`, args
}

// rediscoveryShown caps the list on the Home page.
const rediscoveryShown = 5

type rediscoveryRow struct {
	id          int32
	plays, last int64
}

// checkRediscovery returns the candidates that are still eligible, with live counts and dates.
func (s *Sqlite) checkRediscovery(ctx context.Context, candidates []int32, cutoff time.Time) ([]rediscoveryRow, error) {
	if len(candidates) == 0 {
		return nil, nil
	}
	query, args := rediscoveryCheckQuery(db.ProfileID(ctx), candidates, cutoff)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("check rediscovery: %w", err)
	}
	defer rows.Close()
	var out []rediscoveryRow
	for rows.Next() {
		var r rediscoveryRow
		if err := rows.Scan(&r.id, &r.plays, &r.last); err != nil {
			return nil, fmt.Errorf("check rediscovery: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

const (
	// rediscoveryInterval is the minimum pause between two scans of one profile.
	rediscoveryInterval = time.Minute
	// rediscoveryDuty stretches that pause on slow histories: a scan never takes more than one
	// twentieth of the time.
	rediscoveryDuty = 20
	// rediscoveryFirstWait lets a small history show its list on the very first visit.
	rediscoveryFirstWait = 80 * time.Millisecond
	rediscoveryTimeout   = time.Minute
)

// rediscoveryCache holds identifiers only: at most one small entry per profile, no titles,
// covers or listens. It lives in memory and is rebuilt after a restart.
type rediscoveryCache struct {
	mu      sync.Mutex
	entries map[int32]*rediscoveryEntry
	// running is process wide: scans never pile up, whatever the number of profiles.
	running bool
	closed  bool
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	// interval and firstWait are fields only so that tests can drive the states.
	interval, firstWait time.Duration
}

type rediscoveryEntry struct {
	// Result of the last successful scan. version and cutoff describe what it was asked for.
	scanned         bool
	ids             []int32
	version, cutoff int64
	failed          bool
	next            time.Time
	done            chan struct{}
	// Last revalidation, reused while nothing was written to the database.
	checked                      []rediscoveryRow
	checkedVersion, checkedUntil int64
	checkedValid                 bool
}

func newRediscoveryCache() *rediscoveryCache {
	ctx, cancel := context.WithCancel(context.Background())
	return &rediscoveryCache{entries: map[int32]*rediscoveryEntry{}, ctx: ctx, cancel: cancel,
		interval: rediscoveryInterval, firstWait: rediscoveryFirstWait}
}

// close cancels the running scan and waits for it, before the database is closed.
func (c *rediscoveryCache) close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.cancel()
	c.wg.Wait()
}

// dataVersion changes on every commit made by another connection, so it covers new listens,
// imports, deletions, merges and splits without any schema change.
func (s *Sqlite) dataVersion(ctx context.Context) (int64, error) {
	var version int64
	err := s.statsConnection.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&version)
	return version, err
}

// startRediscovery schedules a scan when the cached selection is outdated and allowed to run.
// The caller holds the cache lock.
func (s *Sqlite) startRediscovery(profile int32, e *rediscoveryEntry, version int64, cutoff, now time.Time) {
	c := s.rediscovery
	outdated := !e.scanned || e.version != version || e.cutoff != cutoff.Unix()
	if !outdated || c.running || c.closed || time.Now().Before(e.next) {
		return
	}
	c.running = true
	done := make(chan struct{})
	e.done = done
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer close(done)
		ctx, cancel := context.WithTimeout(db.WithProfile(c.ctx, profile), rediscoveryTimeout)
		defer cancel()
		start := time.Now()
		ids, err := s.scanRediscovery(ctx, cutoff, now)
		took := time.Since(start)
		c.mu.Lock()
		defer c.mu.Unlock()
		c.running = false
		e.done = nil
		e.next = time.Now().Add(max(c.interval, min(rediscoveryDuty*took, time.Hour)))
		if c.interval == 0 {
			e.next = time.Time{}
		}
		e.failed = err != nil
		if err != nil {
			if c.ctx.Err() == nil {
				logger.FromContext(ctx).Err(err).Msg("Rediscovery scan failed")
			}
			return
		}
		// The version read before the scan is kept, so a write made during it scans again.
		e.scanned, e.ids, e.version, e.cutoff, e.checkedValid = true, ids, version, cutoff.Unix(), false
	}()
}

// GetRediscovery returns up to five much played recordings not heard since cutoff. The full
// history scan runs outside the request; what the request shows is re-read from the candidate
// recordings, so a recording just heard or deleted is never suggested from the cache.
func (s *Sqlite) GetRediscovery(ctx context.Context, cutoff, now time.Time) (db.Rediscovery, error) {
	var out db.Rediscovery
	profile := db.ProfileID(ctx)
	c := s.rediscovery
	if profile <= 0 || c == nil {
		return out, nil
	}
	version, err := s.dataVersion(ctx)
	if err != nil {
		return out, fmt.Errorf("rediscovery version: %w", err)
	}
	c.mu.Lock()
	e := c.entries[profile]
	if e == nil {
		e = &rediscoveryEntry{}
		c.entries[profile] = e
	}
	s.startRediscovery(profile, e, version, cutoff, now)
	if done := e.done; !e.scanned && done != nil {
		wait := c.firstWait
		c.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(wait):
		}
		c.mu.Lock()
	}
	if !e.scanned {
		out.Pending = !e.failed
		c.mu.Unlock()
		return out, nil
	}
	ids, rows := e.ids, e.checked
	// The cutoff moves once a day and makes recordings eligible without any write, so it takes
	// part in the key.
	fresh := e.checkedValid && e.checkedVersion == version && e.checkedUntil == cutoff.Unix()
	c.mu.Unlock()
	if !fresh {
		if rows, err = s.checkRediscovery(ctx, ids, cutoff); err != nil {
			return out, err
		}
		c.mu.Lock()
		e.checked, e.checkedVersion, e.checkedUntil, e.checkedValid = rows, version, cutoff.Unix(), true
		c.mu.Unlock()
	}
	for _, row := range rows {
		item, err := s.rediscoveryItem(ctx, row)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return out, fmt.Errorf("rediscovery item: %w", err)
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// rediscoveryItem loads the display data of one occurrence the profile has heard.
func (s *Sqlite) rediscoveryItem(ctx context.Context, row rediscoveryRow) (db.RediscoveryItem, error) {
	item := db.RediscoveryItem{Track: models.Track{ID: row.id}, Plays: row.plays, LastListen: time.Unix(row.last, 0).UTC()}
	err := s.queryRowContext(ctx, `
		SELECT COALESCE(o.presented_title, (
		    SELECT alias FROM track_aliases
		    WHERE track_id = o.legacy_track_id AND is_primary = 1 ORDER BY alias LIMIT 1
		), '') FROM occurrences o WHERE o.id = ?`, row.id).Scan(&item.Track.Title)
	if err != nil {
		return item, err
	}
	if item.Track.Artists, err = s.artistsForTrack(ctx, row.id); err != nil {
		return item, err
	}
	image, err := s.imageForTrack(ctx, row.id)
	if err != nil {
		return item, err
	}
	item.Track.Image = imageurl.List(ctx, image)
	return item, nil
}
