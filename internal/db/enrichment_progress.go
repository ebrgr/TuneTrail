package db

// EnrichmentProgress counts distinct occurrences of the authorized profile, not repeated listens.
type EnrichmentProgress struct {
	Total, Completed, Pending, Failed, Working, Waiting int64
	Paused                                              bool
	Providers                                           []EnrichmentProviderProgress
}

// EnrichmentProviderProgress exposes configured sources and their retained failures.
type EnrichmentProviderProgress struct {
	ID, Name           string
	Enabled, Available bool
	Failed             int64
	Waiting            bool
}
