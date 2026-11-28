package db

import "context"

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
