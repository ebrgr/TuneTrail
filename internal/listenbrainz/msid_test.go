package listenbrainz

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// TestRecordingMSIDV1 freezes normalization and tuple framing across processes, restores and future consumers.
func TestRecordingMSIDV1(t *testing.T) {
	base := MSIDInput{Recording: "Fictional Track", ArtistCredit: "Fictional Artist"}
	first := RecordingMSID(base)
	require.Equal(t, uuid.Version(5), first.Version())
	require.Equal(t, "920e978b-2de3-5e5d-a2a1-f710290edb58", first.String())
	require.Equal(t, first, RecordingMSID(base))
	require.Equal(t, first, RecordingMSID(MSIDInput{Recording: "  FICTIONAL TRACK ", ArtistCredit: " fictional artist "}))
	empty, album, number := "", "Fictional Album", " 01 "
	duration := int64(180)
	variants := []MSIDInput{
		{Recording: "Other track", ArtistCredit: base.ArtistCredit},
		{Recording: base.Recording, ArtistCredit: "Other artist"},
		{Recording: base.Recording, ArtistCredit: base.ArtistCredit, Release: &empty},
		{Recording: base.Recording, ArtistCredit: base.ArtistCredit, Release: &album},
		{Recording: base.Recording, ArtistCredit: base.ArtistCredit, TrackNumber: &empty},
		{Recording: base.Recording, ArtistCredit: base.ArtistCredit, TrackNumber: &number},
		{Recording: base.Recording, ArtistCredit: base.ArtistCredit, Duration: &duration},
	}
	seen := map[uuid.UUID]bool{first: true}
	for _, input := range variants {
		id := RecordingMSID(input)
		require.False(t, seen[id], input)
		seen[id] = true
	}
	a, b := " ALBUM ", "album"
	require.Equal(t, RecordingMSID(MSIDInput{Recording: "Song", ArtistCredit: "Artist", Release: &a}), RecordingMSID(MSIDInput{Recording: "song", ArtistCredit: "artist", Release: &b}))
	require.Equal(t, RecordingMSID(MSIDInput{Recording: "ΟΣ", ArtistCredit: "İ"}), RecordingMSID(MSIDInput{Recording: "ος", ArtistCredit: "i\u0307"}))
	// Framing prevents delimiter collisions between components.
	require.NotEqual(t, RecordingMSID(MSIDInput{Recording: "a|b", ArtistCredit: "c"}), RecordingMSID(MSIDInput{Recording: "a", ArtistCredit: "b|c"}))
}
