package handlers

import (
	"net/http"
	"strings"

	"github.com/ebrgr/TuneTrail/engine/middleware"
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/listenbrainz"
	"github.com/ebrgr/TuneTrail/internal/listening"
	"github.com/ebrgr/TuneTrail/internal/utils"
)

// LbzPlayingNowHandler projects the ephemeral catalog entry into upstream NowPlayingListen.to_api.
func LbzPlayingNowHandler(store db.TrackStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		now, err := listening.ReadNowPlaying(r.Context(), store)
		if err != nil {
			listenbrainz.WriteError(w, "Cannot fetch user playing now right now.", http.StatusServiceUnavailable)
			return
		}
		user := middleware.ProfileFromContext(r.Context()).Slug
		listens := []any{}
		if now.CurrentlyPlaying {
			artists := make([]string, 0, len(now.Track.Artists))
			for _, artist := range now.Track.Artists {
				artists = append(artists, artist.Name)
			}
			info := map[string]any{}
			if now.Track.Duration > 0 {
				info["duration_ms"] = int64(now.Track.Duration) * 1000
			}
			if now.Track.MbzID != nil {
				info["recording_mbid"] = now.Track.MbzID.String()
			}
			// The cache retains catalog identity, not the original submission metadata.
			metadata := map[string]any{"artist_name": strings.Join(artists, ", "), "track_name": now.Track.Title, "additional_info": info}
			if now.Track.MbzID != nil {
				// The recents screen reads mbid_mapping first, as it does for history items.
				metadata["mbid_mapping"] = map[string]any{"recording_mbid": now.Track.MbzID.String()}
			}
			listens = append(listens, map[string]any{"track_metadata": metadata, "user_name": user, "playing_now": true})
		}
		utils.WriteJSON(w, http.StatusOK, map[string]any{"payload": map[string]any{"count": len(listens), "user_id": user, "playing_now": true, "listens": listens}})
	}
}
