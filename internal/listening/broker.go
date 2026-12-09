package listening

import (
	"fmt"
	"sync"
	"time"

	"github.com/ebrgr/TuneTrail/internal/memkv"
)

// Fixed ceilings for open live streams (ISSUE-084). The total one exists because
// the client address comes from forwardable headers and can be forged.
const (
	MaxStreamsPerClient = 8
	MaxStreams          = 64
)

// broker only carries "something changed" signals, never track data, so a
// subscriber reads the state again under its own profile.
var broker = struct {
	sync.Mutex
	profiles map[int32]map[chan struct{}]struct{}
	clients  map[string]int
	total    int
}{profiles: map[int32]map[chan struct{}]struct{}{}, clients: map[string]int{}}

// Subscribe reserves a stream slot and returns the profile's change signal. The
// release function frees the slot and is safe to call more than once.
func Subscribe(profile int32, client string) (<-chan struct{}, func(), bool) {
	broker.Lock()
	defer broker.Unlock()
	if broker.total >= MaxStreams || broker.clients[client] >= MaxStreamsPerClient {
		return nil, nil, false
	}
	// One buffered slot coalesces bursts and keeps Notify from ever blocking.
	signal := make(chan struct{}, 1)
	if broker.profiles[profile] == nil {
		broker.profiles[profile] = map[chan struct{}]struct{}{}
	}
	broker.profiles[profile][signal] = struct{}{}
	broker.clients[client]++
	broker.total++
	var once sync.Once
	return signal, func() {
		once.Do(func() {
			broker.Lock()
			defer broker.Unlock()
			delete(broker.profiles[profile], signal)
			if len(broker.profiles[profile]) == 0 {
				delete(broker.profiles, profile)
			}
			if broker.clients[client]--; broker.clients[client] == 0 {
				delete(broker.clients, client)
			}
			broker.total--
		})
	}, true
}

// Notify wakes the streams of one profile after its playback state changed.
func Notify(profile int32) {
	broker.Lock()
	defer broker.Unlock()
	for signal := range broker.profiles[profile] {
		select {
		case signal <- struct{}{}:
		default:
		}
	}
}

// State identifies the profile's current playback without touching the database.
// The expiry is zero when nothing is playing.
func State(profile int32) (string, time.Time) {
	value, expiresAt, ok := memkv.Store.GetExpiring(fmt.Sprintf("now-playing:%d", profile))
	entry, valid := value.(NowPlayingEntry)
	if !ok || !valid {
		return "none", time.Time{}
	}
	return fmt.Sprintf("%d.%d", entry.TrackID, entry.StartedAt.Unix()), expiresAt
}
