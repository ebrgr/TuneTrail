package db

import (
	"context"

	"github.com/google/uuid"
)

// OccurrenceCredit identifies one received credit without losing its position or spelling.
type OccurrenceCredit struct {
	Position int
	Name     string
}

// OccurrenceCreditStore exposes explicit linking independently of legacy track editing.
type OccurrenceCreditStore interface {
	GetUnlinkedOccurrenceCredits(context.Context, int32) ([]OccurrenceCredit, error)
	LinkOccurrenceCredit(context.Context, int32, int, string, int32) error
}

// OccurrenceRecording describes the recording identity behind one occurrence (ISSUE-243).
type OccurrenceRecording struct {
	MBID, Source string
	// Siblings counts the other occurrences that share the recording.
	Siblings int64
	// Standalone is true when the occurrence has no legacy track bridge, so only the recording
	// identity tools (not the track metadata form) can change its MusicBrainz ID.
	Standalone bool
}

// RecordingMBIDTakenError reports that a corrected MBID already identifies another recording.
// Occurrence is one occurrence of that recording, offered as the merge destination.
type RecordingMBIDTakenError struct{ Occurrence int32 }

func (e *RecordingMBIDTakenError) Error() string {
	return "MusicBrainz ID belongs to another recording"
}
func (e *RecordingMBIDTakenError) Unwrap() error { return ErrConflict }

// RecordingIdentityStore corrects a declared recording MBID without going through legacy tracks.
type RecordingIdentityStore interface {
	GetOccurrenceRecording(context.Context, int32) (OccurrenceRecording, error)
	// SetOccurrenceRecordingMBID sets or, with uuid.Nil, clears the MBID of the occurrence's own recording.
	SetOccurrenceRecordingMBID(context.Context, int32, uuid.UUID) error
}
