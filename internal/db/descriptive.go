package db

import "github.com/ebrgr/TuneTrail/internal/models"

// DescriptiveValue retains the source needed to attribute displayed metadata.
type DescriptiveValue struct {
	Kind, Value, Source string
}

// MetadataChartRow is one distinct category weighted by listen count.
type MetadataChartRow struct {
	Chart, Value   string
	Count, Covered int64
	Album          *models.Album
}

// ClientCount is one declared listening client weighted by final listen count.
type ClientCount struct {
	Client string
	Count  int64
}
