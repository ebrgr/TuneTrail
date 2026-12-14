package memkv

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestExpiringVersion356 requires value, expiry and revision to belong to the same concurrent write.
func TestExpiringVersion356(t *testing.T) {
	s := NewStore(time.Minute)
	defer s.Close()
	base := time.Now().Add(time.Hour)
	var writers sync.WaitGroup
	writers.Go(func() {
		for n := uint64(1); n <= 1000; n++ {
			s.Update("key", func(any, bool) (any, time.Time) { return n, base.Add(time.Duration(n)) })
		}
	})
	for range 1000 {
		value, revision, expiry, ok := s.GetExpiringVersioned("key")
		if ok {
			require.Equal(t, value, revision)
			require.Equal(t, base.Add(time.Duration(revision)), expiry)
		}
	}
	writers.Wait()
	s.Update("key", func(any, bool) (any, time.Time) { return "expired", time.Now().Add(-time.Second) })
	_, revision, expiry, ok := s.GetExpiringVersioned("key")
	require.False(t, ok)
	require.Zero(t, revision)
	require.True(t, expiry.IsZero())
}
