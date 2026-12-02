package db

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
)

// EnrichmentAbsenceKind names the catalog entity kinds a definitive empty answer can cover.
// The same kinds serve the ISSUE-239 identification marks when they land.
type EnrichmentAbsenceKind string

const (
	EnrichmentAbsenceTrack   EnrichmentAbsenceKind = "track"
	EnrichmentAbsenceRelease EnrichmentAbsenceKind = "release"
	EnrichmentAbsenceArtist  EnrichmentAbsenceKind = "artist"
)

// Valid reports whether the kind addresses one of the catalog entity kinds.
func (k EnrichmentAbsenceKind) Valid() bool {
	switch k {
	case EnrichmentAbsenceTrack, EnrichmentAbsenceRelease, EnrichmentAbsenceArtist:
		return true
	}
	return false
}

// EnrichmentAbsenceRef addresses one entity for the reconsult action.
type EnrichmentAbsenceRef struct {
	Kind EnrichmentAbsenceKind
	ID   int64
}

// EnrichmentAbsenceSource is one source that can answer the entity today: whether its definitive
// empty answer covers the current instance of the source. Name is the user-facing source name.
type EnrichmentAbsenceSource struct {
	Source string
	Name   string
	Marked bool
	State  string
	Reason string
}

// EnrichmentAbsenceItem is one listed entity with no recorded descriptive value.
type EnrichmentAbsenceItem struct {
	Kind    EnrichmentAbsenceKind
	ID      int64
	Title   string
	Artist  string
	Sources []EnrichmentAbsenceSource
}

// EnrichmentAbsencePage is one bounded page of the health-center listing.
type EnrichmentAbsencePage struct {
	Partial      []EnrichmentAbsenceItem
	Failures     []EnrichmentAbsenceItem
	PartialCount int64
	FailureCount int64
	Items        []EnrichmentAbsenceItem
	Count        int64
	Page, Next   int
	More         bool
}

// MetadataReviewValue preserves the source and level of every observed value.
type MetadataReviewValue struct {
	Kind, Value, Source string
	EntityName          string
	Entity              EnrichmentAbsenceRef
}

// MetadataReviewField is one editable manual field; values are newline separated.
type MetadataReviewField struct {
	Entity      EnrichmentAbsenceRef
	Kind, Value string
	EntityName  string
	Present     bool
	Source      string
	Original    string
}

// MetadataReviewGroup presents one entity's fields under its own subtitle.
type MetadataReviewGroup struct {
	Entity EnrichmentAbsenceRef
	Name   string
	Fields []MetadataReviewField
}

// MetadataReview includes the associated levels and the fields still missing.
type MetadataReview struct {
	Artist          string
	Groups          []MetadataReviewGroup
	Summary         []MetadataReviewField
	MissingIdentity []MetadataReviewField
	Title           string
	Item            EnrichmentAbsenceRef
	Values          []MetadataReviewValue
	Fields          []MetadataReviewField
}

// MetadataReviewFingerprint compares the values shown by a form, not authorization or ownership.
// The server separately checks every submitted field against this profile's supported entities.
func MetadataReviewFingerprint(kind, value string) string {
	values := strings.Split(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
	for i := range values {
		values[i] = strings.TrimSpace(values[i])
	}
	values = slices.DeleteFunc(values, func(value string) bool { return value == "" })
	if kind == "genre" || kind == "tag" {
		slices.Sort(values)
		values = slices.Compact(values)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(values, "\n"))))
}
