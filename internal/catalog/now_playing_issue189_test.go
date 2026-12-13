package catalog

import (
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ebrgr/TuneTrail/internal/listening"
	"github.com/ebrgr/TuneTrail/internal/memkv"
	"github.com/ebrgr/TuneTrail/internal/models"
	"github.com/stretchr/testify/require"
)

// playback189 reads the published value without a catalog or historical listen.
func playback189(t *testing.T, profile int32) listening.NowPlayingEntry {
	t.Helper()
	value, found := memkv.Store.Get(fmt.Sprintf("now-playing:%d", profile))
	require.True(t, found)
	entry, ok := value.(listening.NowPlayingEntry)
	require.True(t, ok)
	return entry
}

// TestNowPlaying189Plausibility covers receipt time, clock skew and track lifetime boundaries.
func TestNowPlaying189Plausibility(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		receivedAt := time.Now()
		t.Cleanup(func() { memkv.Store.Delete("now-playing:18901") })
		for _, tc := range []struct {
			name      string
			duration  int32
			requested time.Time
			want      time.Time
		}{
			{"missing timestamp", 180, time.Time{}, receivedAt},
			{"plausible timestamp", 180, receivedAt.Add(-30 * time.Second), receivedAt.Add(-30 * time.Second)},
			{"future tolerance inclusive", 180, receivedAt.Add(5 * time.Second), receivedAt.Add(5 * time.Second)},
			{"too far in future", 180, receivedAt.Add(5*time.Second + time.Nanosecond), receivedAt},
			{"older than duration", 180, receivedAt.Add(-180*time.Second - time.Nanosecond), receivedAt},
			{"unknown duration plausible", 0, receivedAt.Add(-9 * time.Minute), receivedAt.Add(-9 * time.Minute)},
			{"unknown duration too old", 0, receivedAt.Add(-11 * time.Minute), receivedAt},
			{"negative duration fallback", -1, time.Time{}, receivedAt},
		} {
			memkv.Store.Delete("now-playing:18901")
			setNowPlaying(18901, &models.Track{ID: 1, Duration: tc.duration}, tc.requested, receivedAt, listening.SubmittedMetadata{})
			require.Equal(t, tc.want, playback189(t, 18901).StartedAt, tc.name)
		}
		// An exactly exhausted duration is plausible, but already expired.
		setNowPlaying(18901, &models.Track{ID: 1, Duration: 180}, receivedAt.Add(-180*time.Second), receivedAt, listening.SubmittedMetadata{})
		_, found := memkv.Store.Get("now-playing:18901")
		require.False(t, found)
	})
}

// TestNowPlaying189RepeatsAndChanges verifies track identity, explicit starts and profile scope.
func TestNowPlaying189RepeatsAndChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		t.Cleanup(func() { memkv.Store.Delete("now-playing:18902"); memkv.Store.Delete("now-playing:18903") })
		a := &models.Track{ID: 1, Duration: 180}
		b := &models.Track{ID: 2, Duration: 180}
		first := time.Now()
		setNowPlaying(18902, a, time.Time{}, first, listening.SubmittedMetadata{})
		time.Sleep(10 * time.Second)
		setNowPlaying(18902, a, time.Time{}, time.Now(), listening.SubmittedMetadata{})
		require.Equal(t, first, playback189(t, 18902).StartedAt)
		setNowPlaying(18903, a, time.Time{}, time.Now(), listening.SubmittedMetadata{})
		require.Equal(t, time.Now(), playback189(t, 18903).StartedAt)
		setNowPlaying(18902, b, time.Time{}, time.Now(), listening.SubmittedMetadata{})
		require.Equal(t, listening.NowPlayingEntry{TrackID: 2, StartedAt: time.Now()}, playback189(t, 18902))
		time.Sleep(time.Second)
		setNowPlaying(18902, a, time.Time{}, time.Now(), listening.SubmittedMetadata{})
		require.Equal(t, listening.NowPlayingEntry{TrackID: 1, StartedAt: time.Now()}, playback189(t, 18902))
		explicit := time.Now().Add(-5 * time.Second)
		setNowPlaying(18902, a, explicit, time.Now(), listening.SubmittedMetadata{})
		require.Equal(t, explicit, playback189(t, 18902).StartedAt)
		setNowPlaying(18902, a, time.Now().Add(time.Hour), time.Now(), listening.SubmittedMetadata{})
		require.Equal(t, time.Now(), playback189(t, 18902).StartedAt)
		require.Equal(t, first.Add(10*time.Second), playback189(t, 18903).StartedAt)
	})
}

// TestNowPlaying189Expiry proves repeats cannot extend the original deadline.
func TestNowPlaying189Expiry(t *testing.T) {
	for _, tc := range []struct {
		name     string
		duration int32
		lifetime time.Duration
	}{
		{"known duration", 180, 180 * time.Second},
		{"unknown duration", 0, 10 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				t.Cleanup(func() { memkv.Store.Delete("now-playing:18904") })
				a := &models.Track{ID: 1, Duration: tc.duration}
				first := time.Now()
				setNowPlaying(18904, a, first.Add(-30*time.Second), first, listening.SubmittedMetadata{})
				time.Sleep(tc.lifetime - 31*time.Second)
				setNowPlaying(18904, a, time.Time{}, time.Now(), listening.SubmittedMetadata{})
				require.Equal(t, first.Add(-30*time.Second), playback189(t, 18904).StartedAt)
				time.Sleep(time.Second)
				_, found := memkv.Store.Get("now-playing:18904")
				require.False(t, found, "must expire at start plus lifetime")
				setNowPlaying(18904, a, time.Time{}, time.Now(), listening.SubmittedMetadata{})
				require.Equal(t, time.Now(), playback189(t, 18904).StartedAt)
			})
		})
	}
}

// TestNowPlaying189ConcurrentRepeats preserves the first live start under concurrent notifications.
func TestNowPlaying189ConcurrentRepeats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		t.Cleanup(func() { memkv.Store.Delete("now-playing:18905") })
		a := &models.Track{ID: 1, Duration: 180}
		first := time.Now()
		setNowPlaying(18905, a, time.Time{}, first, listening.SubmittedMetadata{})
		time.Sleep(time.Second)
		var wg sync.WaitGroup
		for range 32 {
			wg.Go(func() { setNowPlaying(18905, a, time.Time{}, time.Now(), listening.SubmittedMetadata{}) })
		}
		wg.Wait()
		require.Equal(t, first, playback189(t, 18905).StartedAt)
	})
}
