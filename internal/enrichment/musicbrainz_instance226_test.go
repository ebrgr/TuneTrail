package enrichment

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMusicBrainzURLValidation rejects endpoints that could carry or store a credential. The error
// never echoes the endpoint, because the user's configuration may embed one (ISSUE-226).
func TestMusicBrainzURLValidation(t *testing.T) {
	credential := "usuario:senha-ficticia"
	for _, tc := range []struct {
		name     string
		endpoint string
		wantErr  bool
	}{
		{"official endpoint", "https://musicbrainz.org", false},
		{"http mirror with path", "http://mirror.example.com/mbz", false},
		{"trailing slash", "https://mirror.example.com/mbz/", false},
		{"embedded user", "https://" + credential + "@mirror.example.com/mbz", true},
		{"query", "https://mirror.example.com/mbz?token=abc", true},
		{"fragment", "https://mirror.example.com/mbz#frag", true},
		{"ftp scheme", "ftp://mirror.example.com", true},
		{"no scheme", "mirror.example.com", true},
		{"empty host", "https://", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider, err := NewMusicBrainz(tc.endpoint, "test", &mbCountingBudget{})
			if tc.wantErr {
				require.Error(t, err)
				require.Nil(t, provider)
				require.NotContains(t, err.Error(), credential)
				require.NotContains(t, err.Error(), tc.endpoint)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, provider)
		})
	}
}

// TestMusicBrainzInstanceNeverKeepsTheURL proves the stored identity is a hash of the
// credential-free endpoint, so no part of the configuration reaches stored data.
func TestMusicBrainzInstanceNeverKeepsTheURL(t *testing.T) {
	credential := "alice:senha-ficticia"
	provider, err := NewMusicBrainz("https://musicbrainz.org", "test", &mbCountingBudget{})
	require.NoError(t, err)
	instance := provider.Instance()
	require.Len(t, instance, 64, "sha256 hex")
	require.NotContains(t, instance, "musicbrainz.org")
	require.NotContains(t, instance, credential)
	// The same endpoint spelled with a trailing slash keeps the same instance; a different path
	// is a different instance.
	other, err := NewMusicBrainz("https://musicbrainz.org/", "test", &mbCountingBudget{})
	require.NoError(t, err)
	require.Equal(t, instance, other.Instance())
	mirror, err := NewMusicBrainz("https://musicbrainz.org/other", "test", &mbCountingBudget{})
	require.NoError(t, err)
	require.NotEqual(t, instance, mirror.Instance())
}

// TestInstanceKeyCollapsesLegacyRawURLs maps rows recorded by earlier versions — including URLs
// with embedded credentials — onto the key of the validated endpoint, and leaves opaque values
// such as the Subsonic hash untouched.
func TestInstanceKeyCollapsesLegacyRawURLs(t *testing.T) {
	key := InstanceKey("https://mirror.example.com/mbz")
	for _, raw := range []string{
		"https://mirror.example.com/mbz",
		"https://mirror.example.com/mbz/",
		"https://usuario:senha-ficticia@mirror.example.com/mbz",
		"https://mirror.example.com/mbz?token=abc",
		"https://mirror.example.com/mbz#frag",
	} {
		require.Equal(t, key, InstanceKey(raw), raw)
	}
	require.Equal(t, "test-instance", InstanceKey("test-instance"))
	require.Equal(t, "a1b2c3", InstanceKey("a1b2c3"))
	require.NotEqual(t, key, InstanceKey("https://mirror.example.com/other"))
}
