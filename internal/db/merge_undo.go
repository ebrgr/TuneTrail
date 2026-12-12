package db

import (
	"context"
	"time"
)

// TrackMergeUndo is one track merge that can still be undone (ISSUE-346). Source and Destination
// are the pair exactly as it was merged, which is what UndoTrackMerge expects.
type TrackMergeUndo struct {
	Source, Destination int32
	ExpiresAt           time.Time
}

// TrackMergeUndoStore lists and reverses the recent merges of one track (ISSUE-346).
type TrackMergeUndoStore interface {
	UndoableTrackMerges(ctx context.Context, track int32) ([]TrackMergeUndo, error)
	UndoTrackMerge(ctx context.Context, from, to int32) error
}
