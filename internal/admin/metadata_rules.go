package admin

import (
	"context"
	"errors"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/ingest"
	"github.com/ebrgr/TuneTrail/internal/models"
)

// Metadata rules belong to the owner of a profile (ISSUE-193). Administrators manage only their own, and
// a profile that the actor does not own reads as missing, so a refusal reveals nothing about it.

// MetadataRuleStore is the storage the rule services need.
type MetadataRuleStore interface {
	db.MetadataRuleStore
	GetListeningProfileByID(context.Context, int32) (*models.ListeningProfile, error)
}

// RuleProfile resolves the profile and requires a live session of its owner.
func RuleProfile(ctx context.Context, store MetadataRuleStore, actor *models.User, id int32) (*models.ListeningProfile, error) {
	if actor == nil {
		return nil, ErrUnauthorized
	}
	profile, err := store.GetListeningProfileByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := AuthorizeService(ctx, store, actor, ManageProfile, profile); err != nil {
		if errors.Is(err, ErrForbidden) {
			return nil, db.ErrNotFound
		}
		return nil, err
	}
	if profile.UserID != actor.ID {
		return nil, db.ErrNotFound
	}
	return profile, nil
}

// MetadataRules lists the rules in the order they run, with the origins to suggest.
func MetadataRules(ctx context.Context, store MetadataRuleStore, actor *models.User, profile int32) ([]ingest.Rule, []string, error) {
	if _, err := RuleProfile(ctx, store, actor, profile); err != nil {
		return nil, nil, err
	}
	rules, err := store.MetadataRules(ctx, profile)
	if err != nil {
		return nil, nil, err
	}
	clients, err := store.MetadataRuleClients(ctx, profile)
	return rules, clients, err
}

// SaveMetadataRule creates or edits a rule, which stays inactive.
func SaveMetadataRule(ctx context.Context, store MetadataRuleStore, actor *models.User, profile int32, rule ingest.Rule) (ingest.Rule, error) {
	if _, err := RuleProfile(ctx, store, actor, profile); err != nil {
		return ingest.Rule{}, err
	}
	return store.SaveMetadataRule(ctx, profile, rule)
}

// SetMetadataRuleActive turns the reviewed revision on or off.
func SetMetadataRuleActive(ctx context.Context, store MetadataRuleStore, actor *models.User, profile int32, id, revision int64, active bool) error {
	if _, err := RuleProfile(ctx, store, actor, profile); err != nil {
		return err
	}
	return store.SetMetadataRuleActive(ctx, profile, id, revision, active)
}

// MoveMetadataRule changes the order in which the rules run.
func MoveMetadataRule(ctx context.Context, store MetadataRuleStore, actor *models.User, profile int32, id int64, up bool) error {
	if _, err := RuleProfile(ctx, store, actor, profile); err != nil {
		return err
	}
	return store.MoveMetadataRule(ctx, profile, id, up)
}

// DeleteMetadataRule removes a rule.
func DeleteMetadataRule(ctx context.Context, store MetadataRuleStore, actor *models.User, profile int32, id int64) error {
	if _, err := RuleProfile(ctx, store, actor, profile); err != nil {
		return err
	}
	return store.DeleteMetadataRule(ctx, profile, id)
}

// PreviewMetadataRules simulates the active rules plus the given one without storing anything.
func PreviewMetadataRules(ctx context.Context, store MetadataRuleStore, actor *models.User, profile int32, include int64) (db.RulePreview, error) {
	if _, err := RuleProfile(ctx, store, actor, profile); err != nil {
		return db.RulePreview{}, err
	}
	return store.PreviewMetadataRules(ctx, profile, include)
}
