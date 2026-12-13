package engine_test

import (
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRemovedRelayVariablesConfigureNothing reads the profile relay of the shared server, which started
// with the removed relay variables defined (ISSUE-255).
func TestRemovedRelayVariablesConfigureNothing(t *testing.T) {
	login(t)
	response, err := makeAuthRequest(t, session, "GET", "/account/relay", nil)
	require.NoError(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, 200, response.StatusCode, string(body))
	require.Contains(t, string(body), "Not configured")
	require.NotContains(t, string(body), "fictional-removed-token")
}
