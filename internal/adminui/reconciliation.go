package adminui

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ebrgr/TuneTrail/internal/admin"
	"github.com/ebrgr/TuneTrail/internal/adminweb"
	"github.com/ebrgr/TuneTrail/internal/cfg"
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/i18n"
	"github.com/ebrgr/TuneTrail/internal/ingest"
	"github.com/ebrgr/TuneTrail/internal/models"
	"github.com/ebrgr/TuneTrail/internal/reconciliation"
	"github.com/ebrgr/TuneTrail/internal/webassets"
)

type reconciliationPage struct {
	Job                                                                                       reconciliation.Job
	Rows                                                                                      []reconciliation.Entry
	Origins                                                                                   []string
	Target, Action, Relay, Origin, From, To, Mode, Consent                                    string
	Previous, Next                                                                            string
	Page, Pages, Total, Existing, Eligible, Excluded, Ambiguous, Accepted, Pending, Processed int
	Missing, WrongDestination, Confirm                                                        bool
}

// reconciliationManager binds private files and injection seams without consulting environment credentials.
func (h *Handler) reconciliationManager() (reconciliation.Manager, error) {
	store, ok := h.store.(reconciliation.Store)
	if !ok {
		return reconciliation.Manager{}, db.ErrInvalidInput
	}
	root := h.reconciliationRoot
	if root == "" {
		root = cfg.ConfigDir()
	}
	return reconciliation.Manager{Root: root, Client: h.reconciliationClient, Now: h.now, Store: store}, nil
}

// reconciliationContext serves only administrators operating an explicitly authorized account.
func (h *Handler) reconciliationContext(w http.ResponseWriter, r *http.Request) {
	identity, err := adminweb.SessionIdentity(r, h.store)
	if err == nil {
		err = admin.AuthorizeAction(identity.User, admin.ManageAccounts, nil)
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	var p *models.ListeningProfile
	if err == nil {
		var id int32
		id, err = parseID(parts[2])
		if err == nil {
			p, err = admin.AuthorizeProfile(r.Context(), h.store, identity.User, id)
		}
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	if p.UserID == identity.User.ID {
		http.Redirect(w, r, webassets.AccountTabURL(true, p.ID, webassets.TabReconciliation), 303)
		return
	}
	h.renderProfileTab(w, r, identity, p, webassets.TabReconciliation, false, accountState{}, 200, "")
}

// reconciliationView filters only a complete private snapshot; GET never starts network work.
func (h *Handler) reconciliationView(r *http.Request, p *models.ListeningProfile, self bool) (*reconciliationPage, error) {
	v := &reconciliationPage{Target: webassets.AccountTabURL(self, p.ID, webassets.TabReconciliation), Action: fmt.Sprintf("/admin/profile/%d/reconciliation/", p.ID), Page: 1}
	q := r.URL.Query()
	for k, values := range q {
		if len(values) != 1 || !strings.Contains("|page|origin|from|to|mode|confirm|", "|"+k+"|") {
			return nil, db.ErrInvalidInput
		}
	}
	v.Origin, v.From, v.To, v.Mode = q.Get("origin"), q.Get("from"), q.Get("to"), q.Get("mode")
	if len(v.Origin) > 200 || len(v.From) > 10 || len(v.To) > 10 || (v.Mode != "" && v.Mode != "excluded" && v.Mode != "ambiguous") {
		return nil, db.ErrInvalidInput
	}
	v.Confirm = q.Get("confirm") == "1"
	if q.Get("confirm") != "" && !v.Confirm {
		return nil, db.ErrInvalidInput
	}
	if raw := q.Get("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 2000 {
			return nil, db.ErrInvalidInput
		}
		v.Page = n
	}
	var from, to time.Time
	var err error
	if v.From != "" {
		from, err = time.Parse("2006-01-02", v.From)
		if err != nil {
			return nil, db.ErrInvalidInput
		}
	}
	if v.To != "" {
		to, err = time.Parse("2006-01-02", v.To)
		if err != nil {
			return nil, db.ErrInvalidInput
		}
		to = to.Add(24 * time.Hour)
	}
	if !from.IsZero() && !to.IsZero() && !from.Before(to) {
		return nil, db.ErrInvalidInput
	}
	raw, token, err := h.store.GetProfileRelay(r.Context(), p.ID)
	if err != nil {
		return nil, err
	}
	v.Relay = webassets.AccountTabURL(self, p.ID, webassets.TabRelay)
	if strings.Contains(v.Relay, "?") {
		v.Relay += "&return=reconciliation"
	} else {
		v.Relay += "?return=reconciliation"
	}
	v.Missing = token == ""
	v.WrongDestination = !v.Missing && strings.TrimRight(raw, "/") != reconciliation.APIBase
	if v.Missing || v.WrongDestination {
		return v, nil
	}
	manager, err := h.reconciliationManager()
	if err != nil {
		return nil, err
	}
	v.Job, err = manager.Load(r.Context(), p.ID)
	if err != nil {
		return nil, err
	}
	v.Consent = reconciliation.Confirmation(v.Job)
	origins := map[string]string{}
	v.Origin = ingest.CanonicalOrigin(v.Origin)
	var filtered []reconciliation.Entry
	for _, e := range v.Job.Entries {
		switch e.Status {
		case "existing", "duplicate":
			v.Existing++
		case "new":
			v.Eligible++
		case "excluded":
			v.Excluded++
		case "accepted":
			v.Accepted++
		default:
			if reconciliationAttention(e.Status) {
				v.Ambiguous++
			}
		}
		if e.Receipt != "" {
			v.Processed++
			if e.Status != "accepted" && e.Status != "duplicate" {
				v.Pending++
			}
		}
		if e.Status == "existing" || e.Status == "duplicate" {
			continue
		}
		origin := e.Origin()
		originKey := strings.ToLower(origin)
		if _, exists := origins[originKey]; !exists {
			origins[originKey] = origin
		}
		include := e.Status == "new"
		if v.Mode == "excluded" {
			include = e.Status == "excluded"
		} else if v.Mode == "ambiguous" {
			include = reconciliationAttention(e.Status)
		}
		if !include || v.Origin != "" && !strings.EqualFold(origin, v.Origin) {
			continue
		}
		at := e.Item.ListenedAt
		if !from.IsZero() && at.Before(from) || !to.IsZero() && !at.Before(to) {
			continue
		}
		filtered = append(filtered, e)
	}
	for _, origin := range origins {
		if strings.EqualFold(origin, v.Origin) {
			v.Origin = origin
		}
		if origin != "" {
			v.Origins = append(v.Origins, origin)
		}
	}
	sort.Strings(v.Origins)
	v.Total = len(filtered)
	v.Pages = max(1, (v.Total+49)/50)
	v.Page = min(v.Page, v.Pages)
	lo := min((v.Page-1)*50, len(filtered))
	hi := min(lo+50, len(filtered))
	v.Rows = filtered[lo:hi]
	if v.Page > 1 {
		q.Set("page", strconv.Itoa(v.Page-1))
		v.Previous = v.Target + "?" + q.Encode()
	}
	if v.Page < v.Pages {
		q.Set("page", strconv.Itoa(v.Page+1))
		v.Next = v.Target + "?" + q.Encode()
	}
	return v, nil
}

// reconciliationAction validates all selections against the server-owned manifest.
func (h *Handler) reconciliationAction(w http.ResponseWriter, r *http.Request, id admin.Identity, f *adminweb.PreparedForm, p *models.ListeningProfile, self bool, operation string) {
	for key := range f.Values {
		if key == "csrf_token" || key == "submission_token" || key == "profile_slug" || key == "job" || key == "consent" || key == "exclude" || key == "restore" || key == "exclude-selected" || key == "restore-selected" || key == "restore-all" || strings.HasPrefix(key, "pick-") {
			continue
		}
		h.fail(w, db.ErrInvalidInput)
		return
	}
	manager, err := h.reconciliationManager()
	if err == nil {
		raw, token, e := h.store.GetProfileRelay(r.Context(), p.ID)
		err = e
		if err == nil && (token == "" || strings.TrimRight(raw, "/") != reconciliation.APIBase) {
			err = db.ErrInvalidInput
		}
		if err == nil {
			switch operation {
			case "reconciliation/cancel":
				err = manager.Cancel(r.Context(), p.ID, f.SingleValue("job"))
			case "reconciliation/start":
				err = manager.Start(r.Context(), p.ID, token)
			case "reconciliation/update", "reconciliation/import":
				err = manager.Update(r.Context(), p.ID, token, f.SingleValue("job"), f.SingleValue("consent"))
			case "reconciliation/selection":
				if f.SingleValue("restore-all") == "1" {
					err = manager.ClearExclusions(r.Context(), p.ID, f.SingleValue("job"))
					break
				}
				var keys []string
				restore := f.SingleValue("restore") != "" || f.SingleValue("restore-selected") == "1"
				one := f.SingleValue("exclude")
				if restore {
					one = f.SingleValue("restore")
				}
				if one != "" {
					keys = append(keys, one)
				} else {
					for key, values := range f.Values {
						if strings.HasPrefix(key, "pick-") {
							keys = append(keys, values[0])
						}
					}
				}
				err = manager.Exclude(r.Context(), p.ID, f.SingleValue("job"), keys, restore)
			default:
				err = db.ErrInvalidInput
			}
		}
	}
	if err != nil {
		message := adminText(i18n.ViewOf(w), "recon.error", "The operation could not finish. Your saved choices were kept. Try again.")
		if errors.Is(err, reconciliation.ErrChanged) {
			message = adminText(i18n.ViewOf(w), "recon.changed", "The preview changed or expired. Review the list before importing.")
		}
		h.renderProfileTab(w, r, id, p, webassets.TabReconciliation, self, accountState{Error: message}, http.StatusConflict, "")
		return
	}
	http.Redirect(w, r, webassets.AccountTabURL(self, p.ID, webassets.TabReconciliation), 303)
}

// reconciliationAttention separates ordinary worker backlog from uncertain or rejected listens.
func reconciliationAttention(status string) bool {
	switch status {
	case "ambiguous", "invalid", "pending_identity", "pending_duplicate", "retryable":
		return true
	}
	return false
}
