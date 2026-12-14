package webui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ebrgr/TuneTrail/internal/listening"
)

// playingItem whitelists the public card fields, preferring this playback's metadata.
// Albums stay plain text, including releases that have no recorded listens yet.
func playingItem(slug string, playing listening.NowPlaying) Item {
	item := trackItem(slug, &playing.Track, 0)
	album := strings.TrimSpace(playing.Track.AlbumTitle)
	// The legacy catalog synthesizes a release from the track title when none was sent.
	// Omit that ambiguous fallback unless this submission explicitly names the release.
	if album == strings.TrimSpace(playing.Track.Title) {
		album = ""
	}
	duration := playing.Track.Duration
	var submitted struct {
		Release string `json:"release_name"`
		Info    struct {
			Duration   int32 `json:"duration"`
			DurationMs int32 `json:"duration_ms"`
		} `json:"additional_info"`
	}
	// Invalid cached JSON degrades to catalog data; ingestion normally validates it.
	if json.Unmarshal(playing.Submitted.TrackMeta, &submitted) == nil {
		if name := strings.TrimSpace(submitted.Release); name != "" {
			album = name
		}
		if submitted.Info.Duration > 0 {
			duration = submitted.Info.Duration
		} else if submitted.Info.DurationMs >= 1000 {
			duration = submitted.Info.DurationMs / 1000
		}
	}
	item.Album = album
	if duration > 0 {
		item.Duration = fmt.Sprintf("%d:%02d", duration/60, duration%60)
	}
	return item
}
