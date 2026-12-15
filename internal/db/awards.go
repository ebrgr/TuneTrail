package db

import (
	"context"
	"time"
)

// AchievementRule is an immutable catalog criterion, supplied by the domain layer.
type AchievementRule struct {
	ID, Metric string
	Threshold  int64
}

// ProfileAward is an earned milestone or certification, never a progress record.
// Certification entities use recording IDs for tracks and release IDs for albums.
type ProfileAward struct {
	ID, Kind, Tier                   string
	EntityID, PlaysAtAward, EarnedAt int64
	Name                             string
	RouteID                          int64
}

// AwardsStore evaluates history only after the caller successfully reads historical totals.
type AwardsStore interface {
	ProfileAwards(context.Context, *time.Location, time.Time, int64, []AchievementRule) ([]ProfileAward, error)
}
