package db

// DescriptiveValue retains the source needed to attribute displayed metadata.
type DescriptiveValue struct {
	Kind, Value, Source string
}

// MetadataChartRow is one distinct category weighted by listen count.
type MetadataChartRow struct {
	Chart, Value   string
	Count, Covered int64
}
