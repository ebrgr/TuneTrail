package adminui

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/ebrgr/TuneTrail/internal/admin"
	"github.com/ebrgr/TuneTrail/internal/adminweb"
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/i18n"
	"github.com/ebrgr/TuneTrail/internal/ingest"
	"github.com/ebrgr/TuneTrail/internal/models"
	"github.com/ebrgr/TuneTrail/internal/webassets"
)

// Fixed messages of a refused rule form; their keys live in adminMessages (ISSUE-193).
const (
	msgRuleInvalid = "Check the rule. Text is required, up to 200 characters. A replacement is used only to replace an exact value."
	msgRuleLimit   = "This profile already has the maximum number of rules. Delete one before adding another."
)

// ruleRow is one rule with its place in the order.
type ruleRow struct {
	ingest.Rule
	Number      int
	First, Last bool
}

// ruleStep names the rule of a preview step by its number in the list.
type ruleStep struct {
	ruleRow
	Ignored bool
}

type rulePreviewItem struct {
	db.RulePreviewItem
	Applied []ruleStep
}

// rulesPage is the data of the rules tab.
type rulesPage struct {
	Rules   []ruleRow
	Clients []string
	Max     int
	// Draft keeps what was typed in a refused form for a new rule.
	Draft ingest.Rule
	// Preview is nil unless one was asked for. Included is the number of the rule added to the active
	// ones, or zero.
	Preview  *db.RulePreview
	Included int
	Items    []rulePreviewItem
}

// rulesPage reads the rules of the own profile and, when asked, simulates them without writing.
func (h *Handler) rulesPage(ctx context.Context, actor *models.User, profile int32, st accountState) (*rulesPage, error) {
	rules, clients, err := admin.MetadataRules(ctx, h.store, actor, profile)
	if err != nil {
		return nil, err
	}
	page := &rulesPage{Clients: clients, Max: ingest.MaxRules, Draft: st.Draft}
	numbers := make(map[int64]ruleRow, len(rules))
	for i, rule := range rules {
		row := ruleRow{Rule: rule, Number: i + 1, First: i == 0, Last: i == len(rules)-1}
		page.Rules = append(page.Rules, row)
		numbers[rule.ID] = row
	}
	if st.Preview == "" {
		return page, nil
	}
	var include int64
	if st.Preview != "active" {
		include, err = strconv.ParseInt(st.Preview, 10, 64)
		if err != nil || include <= 0 {
			return nil, db.ErrInvalidInput
		}
	}
	preview, err := admin.PreviewMetadataRules(ctx, h.store, actor, profile, include)
	if err != nil {
		return nil, err
	}
	page.Preview, page.Included = &preview, numbers[include].Number
	for _, item := range preview.Items {
		shown := rulePreviewItem{RulePreviewItem: item}
		for _, step := range item.Steps {
			row := numbers[step.Rule.ID]
			row.Rule = step.Rule
			shown.Applied = append(shown.Applied, ruleStep{ruleRow: row, Ignored: step.Ignored})
		}
		page.Items = append(page.Items, shown)
	}
	return page, nil
}

// rulesAction runs one rule form of the owner. A refused rule returns to the tab with its explanation.
func (h *Handler) rulesAction(w http.ResponseWriter, r *http.Request, identity admin.Identity, f *adminweb.PreparedForm,
	profile *models.ListeningProfile, operation string) {
	number := func(name string) (int64, error) {
		n, err := strconv.ParseInt(f.SingleValue(name), 10, 64)
		if err != nil || n <= 0 {
			return 0, db.ErrInvalidInput
		}
		return n, nil
	}
	ctx, actor := r.Context(), identity.User
	var draft ingest.Rule
	var err error
	notice, key := "Rule updated.", "admin.rules.updated"
	switch operation {
	case "rules/save":
		if !fields(f, "profile_slug", "rule", "revision", "field", "operation", "pattern", "replacement", "origin") {
			err = db.ErrInvalidInput
			break
		}
		// The text is stored exactly as typed, spaces included.
		rule := ingest.Rule{Field: f.SingleValue("field"), Operation: f.SingleValue("operation"), Pattern: f.SingleValue("pattern"),
			Replacement: f.SingleValue("replacement"), Client: f.SingleValue("origin")}
		if f.SingleValue("rule") != "" {
			if rule.ID, err = number("rule"); err == nil {
				rule.Revision, err = number("revision")
			}
			if err != nil {
				break
			}
		} else {
			draft = rule
		}
		_, err = admin.SaveMetadataRule(ctx, h.store, actor, profile.ID, rule)
		notice, key = "Rule saved. A new or changed rule is off: preview it before turning it on.", "admin.rules.saved"
	case "rules/active":
		var id, revision int64
		active := f.SingleValue("active")
		if id, err = number("rule"); err == nil {
			revision, err = number("revision")
		}
		if err != nil || !fields(f, "profile_slug", "rule", "revision", "active") || active != "0" && active != "1" {
			err = db.ErrInvalidInput
			break
		}
		err = admin.SetMetadataRuleActive(ctx, h.store, actor, profile.ID, id, revision, active == "1")
	case "rules/move":
		var id int64
		direction := f.SingleValue("direction")
		if id, err = number("rule"); err != nil || !fields(f, "profile_slug", "rule", "direction") || direction != "up" && direction != "down" {
			err = db.ErrInvalidInput
			break
		}
		err = admin.MoveMetadataRule(ctx, h.store, actor, profile.ID, id, direction == "up")
	case "rules/delete":
		var id int64
		if id, err = number("rule"); err != nil || !fields(f, "profile_slug", "rule", "confirm") || f.SingleValue("confirm") != "1" {
			err = db.ErrInvalidInput
			break
		}
		err = admin.DeleteMetadataRule(ctx, h.store, actor, profile.ID, id)
		notice, key = "Rule deleted.", "admin.rules.deleted"
	}
	if err != nil {
		status, message := errorMessage(err)
		if status != http.StatusBadRequest && status != http.StatusConflict {
			h.fail(w, err)
			return
		}
		switch {
		case errors.Is(err, db.ErrRuleLimit):
			message = msgRuleLimit
		case operation == "rules/save" && status == http.StatusBadRequest:
			message = msgRuleInvalid
		}
		st := accountState{Error: localMessage(i18n.ViewOf(w), message), Draft: draft}
		h.renderProfileTab(w, r, identity, profile, webassets.TabRules, true, st, status, "")
		return
	}
	h.putNoticeData(identity.SessionID, profile.ID, key, notice, nil)
	http.Redirect(w, r, webassets.AccountTabURL(true, profile.ID, webassets.TabRules), http.StatusSeeOther)
}
