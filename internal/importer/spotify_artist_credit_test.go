package importer_test

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestListenBrainzFileSplitsCommaJoinedCreditWithMatchingSpotifyIDs protects the
// import path: a comma-joined artist_name splits only when one Spotify ID exists
// per name, so "Tyler, The Creator" survives whole.
func TestListenBrainzFileSplitsCommaJoinedCreditWithMatchingSpotifyIDs(t *testing.T) {
	lines := []struct{ name, line string }{
		{"split", `{"listened_at":1700000000,"track_metadata":{"artist_name":"A, B","track_name":"Intro","additional_info":{"spotify_artist_ids":["s1","s2"]}}}`},
		{"tyler", `{"listened_at":1700000001,"track_metadata":{"artist_name":"Tyler, The Creator","track_name":"Intro","additional_info":{"spotify_artist_ids":["s1"]}}}`},
		{"mismatch", `{"listened_at":1700000002,"track_metadata":{"artist_name":"Earth, Wind & Fire, Foo","track_name":"Intro","additional_info":{"spotify_artist_ids":["s1","s2"]}}}`},
	}
	store := freshStore(t)
	path := filepath.Join(t.TempDir(), "fictional-listenbrainz.zip")
	f, err := os.Create(path)
	require.NoError(t, err)
	z := zip.NewWriter(f)
	member, err := z.Create("listens/2024/1.jsonl")
	require.NoError(t, err)
	for _, entry := range lines {
		_, err = member.Write([]byte(entry.line + "\n"))
		require.NoError(t, err)
	}
	require.NoError(t, z.Close())
	require.NoError(t, f.Close())
	_, err = upload(t, store, "listenbrainz", path)
	require.NoError(t, err)
	require.Len(t, store.batches, 1)
	require.Len(t, store.batches[0].Items, 3)
	split := store.batches[0].Items[0].Snapshot
	require.Equal(t, []string{"A", "B"}, split.ArtistNames)
	require.Equal(t, "A, B", split.Artist)
	whole := store.batches[0].Items[1].Snapshot
	require.Empty(t, whole.ArtistNames)
	require.Equal(t, "Tyler, The Creator", whole.Artist)
	mismatch := store.batches[0].Items[2].Snapshot
	require.Empty(t, mismatch.ArtistNames)
	require.Equal(t, "Earth, Wind & Fire, Foo", mismatch.Artist)
}
