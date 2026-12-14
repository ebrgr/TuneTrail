package engine

import (
	"testing"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/db/sqlite"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// TestConnectDBConfiguresRelayRuntime proves the returned store already owns immutable runtime hooks.
func TestConnectDBConfiguresRelayRuntime(t *testing.T) {
	logger := zerolog.Nop()
	store, err := connectDB(&logger)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close(t.Context()) })
	concrete, ok := store.(*sqlite.Sqlite)
	require.True(t, ok)
	require.ErrorIs(t, concrete.ConfigureRelayRuntime(relayRuntime()), db.ErrConflict)
}
