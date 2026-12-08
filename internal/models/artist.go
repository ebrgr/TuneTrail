package models

import "github.com/google/uuid"

type Artist struct {
	ID           int32      `json:"id"`
	MbzID        *uuid.UUID `json:"musicbrainz_id"`
	Name         string     `json:"name"`
	Aliases      []string   `json:"aliases"`
	Image        ImageList  `json:"image"`
	ListenCount  int64      `json:"listen_count"`
	TimeListened int64      `json:"time_listened"`
	FirstListen  int64      `json:"first_listen"`
	IsPrimary    bool       `json:"is_primary,omitempty"`
	AllTimeRank  int64      `json:"all_time_rank"`
}

type ImageList struct {
	XS     string `json:"xs"`
	Small  string `json:"small"`
	Medium string `json:"medium"`
	Large  string `json:"large"`
	XL     string `json:"xl"`
}

type SimpleArtist struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

type ArtistWithFullAliases struct {
	ID           int32      `json:"id"`
	MbzID        *uuid.UUID `json:"musicbrainz_id"`
	Name         string     `json:"name"`
	Aliases      []Alias    `json:"aliases"`
	Image        *uuid.UUID `json:"image"`
	ImageSource  string     `json:"image_source,omitempty"`
	ListenCount  int64      `json:"listen_count"`
	TimeListened int64      `json:"time_listened"`
	FirstListen  int64      `json:"first_listen"`
	IsPrimary    bool       `json:"is_primary,omitempty"`

	MBIDSource       string            `json:"mbid_source,omitempty"`
	MBIDDeclaredAt   string            `json:"mbid_declared_at,omitempty"`
	MBIDDeclarations []MBIDDeclaration `json:"mbid_declarations,omitempty"`
	// Metadata is filled only for archive export and restore (ISSUE-103).
	Metadata []DescriptiveObservation `json:"-"`
}

// MBIDDeclaration carries a scoped claim without promoting it to catalog identity.
type MBIDDeclaration struct {
	MBID       uuid.UUID `json:"mbid"`
	Source     string    `json:"source"`
	DeclaredAt string    `json:"declared_at"`
	Instance   string    `json:"instance,omitempty"`
}

// DescriptiveObservation is one profile-scoped descriptive value as an archive carries it. It names
// the source but never the source instance, which can be derived from a private endpoint (ISSUE-103).
type DescriptiveObservation struct {
	Kind       string `json:"kind"`
	Value      string `json:"value"`
	Source     string `json:"source"`
	ObservedAt string `json:"observed_at"`
}
