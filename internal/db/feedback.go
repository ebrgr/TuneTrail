package db

import (
	"context"

	"github.com/google/uuid"
)

// RecordingFeedback uses portable identities rather than catalog foreign keys.
type RecordingFeedback struct {
	RecordingMBID string `json:"recording_mbid,omitempty"`
	RecordingMSID string `json:"recording_msid,omitempty"`
	Score         int    `json:"score"`
	Created       int64  `json:"created_at"`
}

// FeedbackTrack is metadata heard by this profile, never a global catalog lookup.
type FeedbackTrack struct {
	RecordingMBID string
	RecordingMSID string
	OccurrenceID  int32
	Metadata      map[string]any
}

type FeedbackStore interface {
	SetRecordingFeedback(context.Context, RecordingFeedback, bool) error
	RecordingFeedback(context.Context) ([]RecordingFeedback, error)
	FeedbackCatalog(context.Context) ([]FeedbackTrack, error)
	// FeedbackTracks returns the catalog entries of the given occurrences only.
	FeedbackTracks(context.Context, []int32) ([]FeedbackTrack, error)
}

// ValidateRecordingFeedback rejects malformed archive preferences before any writes.
func ValidateRecordingFeedback(f RecordingFeedback) error {
	if (f.RecordingMBID == "") == (f.RecordingMSID == "") || f.Score != -1 && f.Score != 1 || f.Created < 0 {
		return ErrInvalidInput
	}
	raw := f.RecordingMBID
	if raw == "" {
		raw = f.RecordingMSID
	}
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil || id.String() != raw {
		return ErrInvalidInput
	}
	return nil
}
