package engine

import (
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/passwords"
	"github.com/stretchr/testify/require"
)

// These shortcuts apply to this test binary only, before TestMain starts any server.
func init() {
	passwords.UseMinimumCostForTests()
	ingestRecoveryInterval = 20 * time.Millisecond
}

// TestServerKeepsRecoveryInterval pins the pace of the real server.
func TestServerKeepsRecoveryInterval(t *testing.T) {
	require.Equal(t, time.Second, defaultIngestRecoveryInterval)
}
