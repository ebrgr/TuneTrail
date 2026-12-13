package listening

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/memkv"
	"github.com/ebrgr/TuneTrail/internal/models"
)

// SubmittedMetadata carries the playing_now submission that the public
// now-playing endpoint echoes back, exactly like upstream ListenBrainz echoes
// what the client sent. TrackMeta keeps the whole track_metadata object
// verbatim, including every additional_info and mbid_mapping key; its size is
// bounded by the per-submission limit the ingestion endpoint already enforces.
type SubmittedMetadata struct {
	TrackMeta json.RawMessage
}

// NowPlayingEntry stores one live playback independently of recorded history.
type NowPlayingEntry struct {
	TrackID   int32
	StartedAt time.Time
	Metadata  SubmittedMetadata
}

type NowPlaying struct {
	StartedAt        int64             `json:"started_at,omitempty"`
	CurrentlyPlaying bool              `json:"currently_playing"`
	Track            models.Track      `json:"track"`
	Submitted        SubmittedMetadata `json:"-"`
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
	return NowPlaying{CurrentlyPlaying: true, Track: *track, StartedAt: entry.StartedAt.Unix(), Submitted: entry.Metadata}, nil
}
