package enrichment

import (
	"github.com/ebrgr/TuneTrail/internal/ingest"
	"github.com/stretchr/testify/require"
	"testing"
)

// TestNavidromePresentation265 keeps collaboration matches bounded by identity evidence.
func TestNavidromePresentation265(t *testing.T) {
	base := ingest.Snapshot{Title: "Canção Azul", Artist: "Aurora, Horizonte featuring Vento", Release: "Álbum Novo", DurationMS: 180000, TrackNumber: 2, DiscNumber: 1}
	song := subsonicSong{Title: "Cancao  Azul", Artist: "Horizonte", Album: "Album Novo", Duration: 181, Track: 2, Disc: 1}
	require.True(t, songMatches(base, song))
	for _, tc := range []struct {
		name   string
		change func(*subsonicSong)
		reason string
	}{
		{"title", func(s *subsonicSong) { s.Title = "Other" }, "title_not_found"},
		{"artist", func(s *subsonicSong) { s.Artist = "Horizon" }, "artist_differs"},
		{"edition", func(s *subsonicSong) { s.Album = "Album Novo Deluxe" }, "album_differs"},
		{"duration", func(s *subsonicSong) { s.Duration = 183 }, "duration_differs"},
		{"track", func(s *subsonicSong) { s.Track = 3 }, "track_differs"},
		{"disc", func(s *subsonicSong) { s.Disc = 2 }, "disc_differs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copy := song
			tc.change(&copy)
			require.False(t, songMatches(base, copy))
			require.Equal(t, tc.reason, songMismatch(base, copy))
		})
	}
	require.False(t, artistCreditMatches("Artisan", "Art"))
	require.False(t, artistCreditMatches("Aurora", "Aurora featuring Vento"))
}
