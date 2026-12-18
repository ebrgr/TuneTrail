package listening

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStreamBrokerCoalescesAndEnforcesBothCeilings checks isolation, coalescing and both stream ceilings.
func TestStreamBrokerCoalescesAndEnforcesBothCeilings(t *testing.T) {
	first, releaseFirst, ok := Subscribe(8401, "client-0")
	require.True(t, ok)
	other, releaseOther, ok := Subscribe(8402, "client-0")
	require.True(t, ok)
	Notify(8401)
	Notify(8401)
	require.Len(t, first, 1, "bursts coalesce and never block")
	require.Empty(t, other, "another profile must not wake")
	releases := []func(){releaseFirst, releaseOther}
	for i := 2; i < MaxStreamsPerClient; i++ {
		_, release, ok := Subscribe(8401, "client-0")
		require.True(t, ok)
		releases = append(releases, release)
	}
	_, _, ok = Subscribe(8401, "client-0")
	require.False(t, ok, "per-client ceiling")
	for i := len(releases); i < MaxStreams; i++ {
		_, release, ok := Subscribe(8401, fmt.Sprintf("client-%d", i))
		require.True(t, ok)
		releases = append(releases, release)
	}
	_, _, ok = Subscribe(8403, "fresh")
	require.False(t, ok, "total ceiling")
	releaseOther()
	releaseOther() // a double release must not free a second slot
	_, release, ok := Subscribe(8403, "fresh")
	require.True(t, ok)
	_, _, ok = Subscribe(8403, "fresher")
	require.False(t, ok)
	release()
	for _, free := range releases {
		free()
	}
	require.Empty(t, broker.profiles)
	require.Empty(t, broker.browsers.clients)
	require.Zero(t, broker.browsers.total)
}
