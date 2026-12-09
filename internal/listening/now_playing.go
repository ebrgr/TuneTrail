package listening

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/memkv"
	"github.com/ebrgr/TuneTrail/internal/models"
)

// NowPlayingEntry stores one live playback independently of recorded history.
type NowPlayingEntry struct {
	TrackID   int32
	StartedAt time.Time
}

type NowPlaying struct {
	StartedAt        int64        `json:"started_at,omitempty"`
	CurrentlyPlaying bool         `json:"currently_playing"`
	Track            models.Track `json:"track"`
}

// ReadNowPlaying clears only the stale cache entry observed before the lookup.
func ReadNowPlaying(ctx context.Context, s db.TrackStore) (NowPlaying, error) {
	key := fmt.Sprintf("now-playing:%d", db.ProfileID(ctx))
	value, version, ok := memkv.Store.GetVersioned(key)
	if !ok {
		return NowPlaying{}, nil
	}
	entry, ok := value.(NowPlayingEntry)
	if !ok {
		return NowPlaying{}, fmt.Errorf("invalid now-playing cache value")
	}
	track, err := s.GetTrack(ctx, db.GetTrackOpts{ID: entry.TrackID, AllowUnplayed: true})
	if errors.Is(err, db.ErrNotFound) {
		// Only a real removal wakes live streams (ISSUE-084).
		if memkv.Store.DeleteVersion(key, version) {
			Notify(db.ProfileID(ctx))
		}
		return NowPlaying{}, nil
	}
	if err != nil {
		return NowPlaying{}, err
	}
	return NowPlaying{CurrentlyPlaying: true, Track: *track, StartedAt: entry.StartedAt.Unix()}, nil
}
