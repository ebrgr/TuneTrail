package db

import (
	"context"
	"errors"
	"time"
)

// IngestHealthStore provides profile diagnostics and manual recovery.
type IngestHealthStore interface {
	EnrichmentProgress(context.Context, int32) (EnrichmentProgress, error)
	IngestHealth(context.Context, int32, ...int) (IngestHealth, error)
	IngestInbox(context.Context, int32, *int64, time.Time, time.Time) ([]IngestInboxGroup, error)
	ReprocessIngest(context.Context, int32, int32, string) error
	ReprocessAllIngest(context.Context, int32, int32) error
	SetIngestReview(context.Context, int32, bool) error
	ResolveIngestReview(context.Context, int32, int32, IngestReviewDecision) error
	ResolveIngestReviewBatch(context.Context, int32, int32, string, string) error
	IngestDiscardPreview(context.Context, int32, string, int) (IngestDiscardPreview, error)
	DiscardIngestPending(context.Context, int32, int32, string, string) error
	ListenProvenance(context.Context, int32, int32, int64, ...string) ([]ListenProvenance, error)
	SearchMetadataReview(context.Context, int32, EnrichmentAbsenceRef, string, string) (MetadataReview, error)
	MetadataReview(context.Context, int32, EnrichmentAbsenceRef) (MetadataReview, error)
	MetadataReceiptReview(context.Context, int32, string) (MetadataReview, error)
	SaveManualMetadata(context.Context, int32, EnrichmentAbsenceRef, []MetadataReviewField) error
	EnrichmentAbsences(context.Context, int32, int) (EnrichmentAbsencePage, error)
	ReconsultEnrichmentAbsences(context.Context, int32, []EnrichmentAbsenceRef) error
}

type IngestHealth struct {
	UndatedListenCount                      int64
	Sources                                 []IngestSource
	Decisions                               []IngestDecision
	Relay                                   []IngestDelivery
	Open                                    int
	Pause                                   string
	RelayTracked                            bool
	Failures                                []IngestFailure
	FailureCount                            int
	Reviews                                 []IngestReview
	ReviewCount, ReviewPrevious, ReviewNext int
	ReviewAvailable, ReviewEnabled          bool
	ReviewSame, ReviewDifferent             IngestReviewBatch
	SourcePrevious, SourceNext              int
	Quality                                 IngestQuality
}

// IngestQuality groups the conservative, read-only quality indicators of the health page.
// Every number is a plain count explained on the screen; nothing here triggers an alarm.
type IngestQuality struct {
	// TotalListens counts every listen of the profile.
	TotalListens int64
	// MissingPlayed counts listens without a measured play time: the catalog track length is the estimate.
	MissingPlayed int64
	// MissingAll counts listens without any duration, measured or catalog: they add zero to time totals.
	MissingAll int64
	// EstimatedTimes counts receipts that arrived without a source timestamp.
	EstimatedTimes int64
	// FutureTimes counts receipts claiming a time more than one day after they were received.
	FutureTimes int64
	// DuplicateReceipts counts receipts decided as duplicates of an existing listen.
	DuplicateReceipts int64
	// DuplicateBySource breaks the duplicate total down by source, largest first (bounded).
	DuplicateBySource []IngestQualityGroup
	// StaleSources counts sources with no submission for seven days or more.
	StaleSources int64
	// StaleSourceList lists the quiet sources, oldest first (bounded).
	StaleSourceList []IngestStaleSource
	// LargestGapDays is the longest stretch between consecutive dated listens, only when a week or more.
	LargestGapDays int64
	// SuspiciousExamples lists the latest suspicious-time receipts (bounded).
	SuspiciousExamples []IngestQualityExample
	// DuplicateExamples lists the latest duplicate receipts (bounded).
	DuplicateExamples []IngestQualityExample
}

// IngestQualityGroup is one bounded source bucket of the duplicate total.
type IngestQualityGroup struct {
	Source string
	Count  int64
}

// IngestStaleSource lists a source without submissions for the conservative quiet window.
type IngestStaleSource struct {
	Integration, Source, Client string
	Received                    time.Time
}

// IngestQualityExample is a bounded display row for suspicious times and duplicate receipts.
type IngestQualityExample struct {
	Source               string
	ListenedAt, Received time.Time
	Precision            string
}

// IngestFailure is the credential-free projection of a parked receipt.
type IngestFailure struct {
	Receipt, Source, Reason string
	Attempts                int64
	Parked                  time.Time
}

type IngestSource struct {
	Integration, Source, Client, Precision, Delivery string
	Received                                         time.Time
}

type IngestDecision struct {
	Value, Reason, Rule, Precision, CandidateCount string
	DeltaSeconds, RecordingMatch, ReleaseDiffers   string
	At                                             time.Time
	TrustedExternalID                              bool
}

type IngestDelivery struct {
	State, Reason string
	Attempts      int64
}

type ListenProvenance struct {
	Origin, Precision, Delivery, Reason, Rule string
	Received                                  *time.Time
}

// IngestReview contains only displayable evidence scoped to the authorized profile.
type IngestReview struct {
	Receipt, Source, Title, Reason, Precision, Rule string
	Received                                        time.Time
	ListenedAt                                      *time.Time
	Version                                         int64
	CanKeep                                         bool
	Candidates                                      []IngestReviewCandidate
}

type IngestReviewCandidate struct {
	Event, Title string
	At           time.Time
}

type IngestReviewDecision struct {
	Receipt, Candidate, Value string
	Version                   int64
}

// IngestReviewBatch describes the next bounded batch and its receipt-version digest.
type IngestReviewBatch struct {
	Digest string
	Count  int
}

// IngestInboxGroup describes receipts for one key and client in the selected window.
type IngestInboxGroup struct {
	Key                                          int64
	Client, Label                                string
	KeyPresent                                   bool
	Total, Accepted, Duplicate, Invalid, Pending int64
	Missing, Incomplete                          int64
	Origin                                       IngestInboxOrigin
	Examples                                     [2]*IngestInboxExample
}

// IngestInboxExample is the safe display projection of a receipt snapshot.
type IngestInboxExample struct {
	// Receipt supports a profile-authorized review even before a listen is identified.
	Receipt               string
	Title, Artist, Client string
	At                    time.Time
}

// ErrIngestDiscardListen directs linked receipts to the normal listen deletion flow.
var ErrIngestDiscardListen = errors.New("use listen deletion for this receipt")

type IngestDiscardPreview struct {
	Receipts   []IngestDiscardReceipt
	Batch      IngestReviewBatch
	Page, Next int
	More       bool
}

type IngestDiscardReceipt struct {
	Receipt, State, Source, Reason, ParkReason, Digest string
	Received                                           time.Time
}

// IngestInboxOrigin contains only bounded, declared source labels, never the raw snapshot.
type IngestInboxOrigin struct {
	Client, SubmissionClient, MediaPlayer, ClientVersion string
}
