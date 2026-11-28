package sqlite

import (
	"testing"

	"github.com/ebrgr/TuneTrail/internal/enrichment"
	"github.com/stretchr/testify/require"
)

// TestEnrichmentSettingsSync checks replacement of stored choices and atomic failure.
func TestEnrichmentSettingsSync(t *testing.T) {
	s := convertedOccurrenceFixture(t)
	r := enrichment.NewRegistry()
	require.NoError(t, r.Register(chainDescriptor("first", 100, enrichment.ChainIdentity), nil))
	require.NoError(t, r.Register(chainDescriptor("second", 200, enrichment.ChainIdentity), nil))
	require.NoError(t, s.ConfigureEnrichmentProviders(t.Context(), r))
	require.NoError(t, s.SyncEnrichmentProviderSettings(t.Context(), []EnrichmentProviderSetting{
		{ID: "first", Enabled: false, Priority: 40},
		{ID: "second", Enabled: true, Priority: 30},
	}))
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM enrichment_providers WHERE id='first' AND enabled=0 AND priority=40`))
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM enrichment_providers WHERE id='second' AND enabled=1 AND priority=30`))
	require.Error(t, s.SyncEnrichmentProviderSettings(t.Context(), []EnrichmentProviderSetting{
		{ID: "first", Enabled: true, Priority: 1},
		{ID: "missing", Enabled: true, Priority: 2},
	}))
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM enrichment_providers WHERE id='first' AND enabled=0 AND priority=40`))
	require.Error(t, s.SyncEnrichmentProviderSettings(t.Context(), []EnrichmentProviderSetting{{ID: "first", Priority: -1}}))
	require.Error(t, s.SyncEnrichmentProviderSettings(t.Context(), []EnrichmentProviderSetting{{ID: "first"}, {ID: "first"}}))
}
