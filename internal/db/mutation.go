package db

// CatalogPlan is a point-in-time review of one global catalog operation.
// Fingerprint is opaque and must be checked again in the write transaction.
type CatalogPlan struct {
	Action, Kind string
	From, To     int32
	ReplaceImage bool
	// ClearSourceMBID clears a standalone source occurrence's MBID before a track merge (ISSUE-243).
	ClearSourceMBID bool
	// ClearDestinationMBID applies the same cleanup to a standalone merge destination.
	ClearDestinationMBID                                                                       bool
	SourceName, DestinationName, SourceImage, DestinationImage                                 string
	SourceTracks, SourceAlbums, SourceListens, RemovedTracks, RemovedListens, DuplicateListens int64
	DestinationProfiles                                                                        []CatalogImpactProfile
	Profiles                                                                                   []CatalogImpactProfile
	SourceMBID, DestinationMBID                                                                string
	SourceAliases, DestinationAliases                                                          []string
	SourceArtists, DestinationArtists                                                          []CatalogImpactArtist
	RemovedAlbums                                                                              int64
	AffectedTrackIDs                                                                           []int32
	Fingerprint                                                                                string
}
type CatalogImpactProfile struct {
	ID      int32
	Name    string
	Listens int64
}

type CatalogImpactArtist struct {
	ID      int32
	Name    string
	Primary bool
}
