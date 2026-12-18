package listening

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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
	Token            string            `json:"-"` // Revision of the exact snapshot read for HTML.
	StartedAt        int64             `json:"started_at,omitempty"`
	CurrentlyPlaying bool              `json:"currently_playing"`
	Track            models.Track      `json:"track"`
	Submitted        SubmittedMetadata `json:"-"`
}

// DisplayInfo returns the release name and duration (seconds) shown for this playback,
// preferring what the player submitted over the shared catalog (ISSUE-389).
// The album page and the network display route share it so they cannot diverge.
func (n NowPlaying) DisplayInfo() (album string, duration int32) {
	album = strings.TrimSpace(n.Track.AlbumTitle)
	// The legacy catalog synthesizes a release from the track title when none was sent.
	// Omit that ambiguous fallback unless this submission explicitly names the release.
	if album == strings.TrimSpace(n.Track.Title) {
		album = ""
	}
	duration = n.Track.Duration
	var submitted struct {
		Release string `json:"release_name"`
		Info    struct {
			Duration   int32 `json:"duration"`
			DurationMs int32 `json:"duration_ms"`
		} `json:"additional_info"`
	}
	// Invalid cached JSON degrades to catalog data; ingestion normally validates it.
	if json.Unmarshal(n.Submitted.TrackMeta, &submitted) == nil {
		if name := strings.TrimSpace(submitted.Release); name != "" {
			album = name
		}
		if submitted.Info.Duration > 0 {
			duration = submitted.Info.Duration
		} else if submitted.Info.DurationMs >= 1000 {
			duration = submitted.Info.DurationMs / 1000
		}
	}
	return album, duration
}

// ReadNowPlaying pairs the token with the submitted snapshot and clears only the stale entry observed.
func ReadNowPlaying(ctx context.Context, s db.TrackStore) (NowPlaying, error) {
	key := fmt.Sprintf("now-playing:%d", db.ProfileID(ctx))
	value, version, ok := memkv.Store.GetVersioned(key)
	if !ok {
		return NowPlaying{Token: "none"}, nil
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
		return NowPlaying{Token: "none"}, nil
	}
	if err != nil {
		return NowPlaying{}, err
	}
	return NowPlaying{Token: playbackToken(version), CurrentlyPlaying: true, Track: *track, StartedAt: entry.StartedAt.Unix(), Submitted: entry.Metadata}, nil
}
