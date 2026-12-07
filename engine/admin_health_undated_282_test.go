package engine

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestHealthUndatedLine282 shows the undated count only for a profile that has such listens.
func TestHealthUndatedLine282(t *testing.T) {
	a := taskApp139(t) // profiles 2 and 3 each have one listen in 1970; profile 1 has none
	with := a.request(http.MethodGet, "/admin/health?profile=2", "", "", true)
	require.Equal(t, http.StatusOK, with.Code, with.Body.String())
	require.Contains(t, with.Body.String(), "Listens without a reliable date (before 1971-01-01 UTC): 1")
	without := a.request(http.MethodGet, "/admin/health?profile=1", "", "", true)
	require.Equal(t, http.StatusOK, without.Code, without.Body.String())
	require.NotContains(t, without.Body.String(), "Listens without a reliable date")
}
