package enrichment

import "github.com/ebrgr/TuneTrail/internal/enrichment/types"

// Compatibility values are retained for tests; production reads the leaf directly.
var (
	Chains                 = types.Chains
	SubsonicDescriptor     = types.SubsonicDescriptor
	MusicBrainzDescriptor  = types.MusicBrainzDescriptor
	ListenBrainzDescriptor = types.ListenBrainzDescriptor
)

// NewRegistry constructs the shared in-memory provider registry.
func NewRegistry() *Registry { return types.NewRegistry() }
