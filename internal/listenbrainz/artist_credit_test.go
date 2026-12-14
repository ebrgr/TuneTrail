package listenbrainz

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestCommaJoinedCreditSplitsOnlyWithMatchingSpotifyIDCount protects the guarded
// comma split: one Spotify ID per name, never a blind split.
func TestCommaJoinedCreditSplitsOnlyWithMatchingSpotifyIDCount(t *testing.T) {
	for _, tc := range []struct {
		name   string
		artist string
		ids    []string
		want   []string
	}{
		{"three names and three IDs", "Pineapple StormTv, Sant, Tiago Mac", []string{"s1", "s2", "s3"}, []string{"Pineapple StormTv", "Sant", "Tiago Mac"}},
		{"two names and two IDs", "A, B", []string{"s1", "s2"}, []string{"A", "B"}},
		{"irregular spacing", "A ,B , C", []string{"s1", "s2", "s3"}, []string{"A", "B", "C"}},
		{"single ID keeps Tyler whole", "Tyler, The Creator", []string{"s1"}, nil},
		{"no IDs", "A, B", nil, nil},
		{"count mismatch keeps credit whole", "Earth, Wind & Fire, Foo", []string{"s1", "s2"}, nil},
		{"empty part refuses the split", "A,, B", []string{"s1", "s2"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, InferArtistNamesFromSpotifyIDs(tc.artist, tc.ids))
		})
	}
}

// TestInferredArtistNamesKeepsExplicitListOverSpotifyIDs protects the explicit
// artist_names array from being overridden by the ID-based inference.
func TestInferredArtistNamesKeepsExplicitListOverSpotifyIDs(t *testing.T) {
	explicit := LbzTrackMeta{
		ArtistName: "Joined, Credit",
		AdditionalInfo: LbzAdditionalInfo{
			ArtistNames:      []string{"Explicit", "List"},
			SpotifyArtistIDs: []string{"s1", "s2"},
		},
	}
	require.Equal(t, []string{"Explicit", "List"}, explicit.InferredArtistNames())

	split := LbzTrackMeta{ArtistName: "A, B", AdditionalInfo: LbzAdditionalInfo{SpotifyArtistIDs: []string{"s1", "s2"}}}
	require.Equal(t, []string{"A", "B"}, split.InferredArtistNames())

	// The count guard cannot read semantics: a two-ID submission would split
	// this credit; a single ID keeps it whole, which is the protected case.
	whole := LbzTrackMeta{ArtistName: "Tyler, The Creator", AdditionalInfo: LbzAdditionalInfo{SpotifyArtistIDs: []string{"s1"}}}
	require.Nil(t, whole.InferredArtistNames())
}

// TestMalformedSpotifyIDsNeverRejectTheListen protects submissions whose
// spotify_artist_ids is not a string list: the hint is dropped, the listen stays.
func TestMalformedSpotifyIDsNeverRejectTheListen(t *testing.T) {
	for _, raw := range []string{`"s1"`, `[1,2]`, `{"id":"s1"}`, `7`} {
		var meta LbzTrackMeta
		require.NoError(t, json.Unmarshal([]byte(`{"artist_name":"A, B","additional_info":{"spotify_artist_ids":`+raw+`}}`), &meta), raw)
		require.Nil(t, meta.InferredArtistNames(), raw)
	}
}
