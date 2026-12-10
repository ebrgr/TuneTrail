package reconciliation

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/ebrgr/TuneTrail/internal/dedup"
	"github.com/ebrgr/TuneTrail/internal/ingest"
	"github.com/google/uuid"
)

var ErrChanged = errors.New("reconciliation changed; review it again")

// Store keeps admission and read-only planning in the existing ingestion pipeline.
type Store interface {
	ReconciliationProfileExists(context.Context, int32) error
	PreviewReconciliation(context.Context, int32, []ingest.Item) ([]string, error)
	AdmitOccurrence(context.Context, ingest.Batch) ([]ingest.Result, error)
	ReconciliationReceipts(context.Context, int32, []string) (map[string]string, error)
}
type Manager struct {
	Root   string
	Client Client
	Now    func() time.Time
	Store  Store
}
type Entry struct {
	Item                 ingest.Item
	Key, Status, Receipt string
}
type Job struct {
	Remembered                                 int `json:"-"`
	Total, Done                                int
	Version                                    int
	Profile                                    int32
	ID, Account, Phase, Digest, Error, Consent string
	ExportID                                   int64
	AvoidExportID                              int64 `json:",omitempty"`
	Updated, Next                              time.Time
	Entries                                    []Entry
}
type Choices struct {
	Version int
	Keys    map[string]bool
}

// clock uses an injected clock only for tests and deterministic presentation fixtures.
func (m Manager) clock() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// accountFile names an account through a digest; usernames never become filesystem paths.
func accountFile(dir, account string) string {
	return filepath.Join(dir, "excluded-"+ingest.Digest([]byte(account))+".json")
}

// readJob distinguishes absent state from corrupted or incompatible private files.
func readJob(dir string) (Job, error) {
	var j Job
	err := ReadJSON(filepath.Join(dir, "job.json"), &j)
	if errors.Is(err, os.ErrNotExist) {
		return Job{}, nil
	}
	if err != nil {
		return j, err
	}
	if j.Version != 1 || len(j.Entries) > MaxItems || j.ID == "" || j.Account == "" {
		return j, errors.New("invalid reconciliation job")
	}
	return j, nil
}

// choices returns only remembered exclusions for the authenticated remote account.
func choices(dir, account string) (Choices, error) {
	c := Choices{Version: 1, Keys: map[string]bool{}}
	if account == "" {
		return c, nil
	}
	err := ReadJSON(accountFile(dir, account), &c)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if c.Version != 1 || c.Keys == nil || len(c.Keys) > MaxItems {
		return c, errors.New("invalid reconciliation choices")
	}
	return c, nil
}

// applyChoices derives UI exclusions without rewriting original listen metadata.
func applyChoices(j *Job, c Choices) {
	for n := range j.Entries {
		e := &j.Entries[n]
		if e.Status == "excluded" && !c.Keys[e.Key] {
			e.Status = "new"
		}
		if e.Status == "new" && c.Keys[e.Key] {
			e.Status = "excluded"
		}
	}
}

// refresh updates duplicate and accepted outcomes without external calls or admission.
func (m Manager) refresh(ctx context.Context, p int32, j *Job) error {
	if len(j.Entries) == 0 {
		return nil
	}
	items := make([]ingest.Item, len(j.Entries))
	var ids []string
	for n, e := range j.Entries {
		items[n] = e.Item
		if e.Receipt != "" {
			ids = append(ids, e.Receipt)
		}
	}
	decisions, err := m.Store.PreviewReconciliation(ctx, p, items)
	if err != nil {
		return err
	}
	states, err := m.Store.ReconciliationReceipts(ctx, p, ids)
	if err != nil {
		return err
	}
	for n := range j.Entries {
		e := &j.Entries[n]
		if e.Receipt != "" {
			e.Status = states[e.Receipt]
			if e.Status == "" {
				e.Status = "ambiguous"
			}
			continue
		}
		if j.Phase == "complete" && e.Status != "new" && e.Status != "excluded" {
			continue
		}
		e.Status = decisions[n]
	}
	return nil
}

// Load renews snapshot review time without contacting ListenBrainz or writing receipts on GETs.
func (m Manager) Load(ctx context.Context, p int32) (Job, error) {
	var job Job
	err := m.withProfile(ctx, p, func(dir string) error {
		var err error
		job, err = readJob(dir)
		if job.ID != "" && job.Profile != p {
			return ErrChanged
		}
		if err != nil {
			return err
		}
		// Renew only the stored timestamp; derived statuses and consent stay untouched.
		stored := job
		job.Entries = append([]Entry(nil), job.Entries...)
		if err = m.refresh(ctx, p, &job); err != nil {
			return err
		}
		c, err := choices(dir, job.Account)
		if err == nil {
			applyChoices(&job, c)
			job.Remembered = len(c.Keys)
		}
		if err == nil && job.Phase == "ready" {
			stored.Updated = m.clock()
			job.Updated = stored.Updated
			err = saveJob(dir, stored)
		}
		return err
	})
	return job, err
}

// saveJob persists the recovery cursor after every durable admission batch.
func saveJob(dir string, j Job) error { return WriteJSON(filepath.Join(dir, "job.json"), j) }

// Start validates ownership and queues/reuses the official export only after an explicit action.
func (m Manager) Start(ctx context.Context, p int32, token string) error {
	return m.withProfile(ctx, p, func(dir string) error {
		account, err := m.Client.Account(ctx, token)
		if err != nil {
			return err
		}
		old, err := readJob(dir)
		if err != nil {
			return err
		}
		if old.Account == account && (old.Phase == "importing" || old.Phase == "waiting" || old.Phase == "requesting") {
			return ErrChanged
		}
		j := Job{Version: 1, Profile: p, ID: uuid.NewString(), Account: account, Phase: "requesting", Updated: m.clock()}
		// A cancelled or failed export must not be selected again from the remote list.
		if old.Account == account && old.Phase == "failed" {
			j.AvoidExportID = old.ExportID
			if j.AvoidExportID == 0 {
				j.AvoidExportID = old.AvoidExportID
			}
		}
		if err := saveJob(dir, j); err != nil {
			return err
		}
		return m.exportStep(ctx, dir, token, &j)
	})
}

// exportStep saves the export ID immediately, so a timed-out creation is recovered by listing.
func (m Manager) exportStep(ctx context.Context, dir, token string, j *Job) error {
	var e Export
	var err error
	if j.ExportID == 0 {
		e, err = m.Client.begin(ctx, token, m.clock(), j.AvoidExportID)
	} else {
		e, err = m.Client.Status(ctx, token, j.ExportID)
	}
	if errors.Is(err, ErrNotFound) {
		return failExport(dir, j, "export_missing")
	}
	if err != nil {
		return err
	}
	j.ExportID = e.ID
	j.Phase = "waiting"
	j.Next = m.clock().Add(30 * time.Second)
	if err := saveJob(dir, *j); err != nil {
		return err
	}
	switch e.Status {
	case "failed":
		return failExport(dir, j, "export_failed")
	case "waiting", "in_progress":
		return nil
	case "completed":
		items, err := m.Client.Download(ctx, token, e.ID, dir)
		if err != nil {
			reason := "download_failed"
			if errors.Is(err, ErrLimit) {
				reason = "export_limit"
			} else if errors.Is(err, ErrFormat) {
				reason = "export_format"
			} else if errors.Is(err, ErrNotFound) {
				reason = "export_missing"
			}
			return failExport(dir, j, reason)
		}
		// Sorting gives overlapping exports a deterministic order; equal rows retain multiplicity.
		sort.SliceStable(items, func(a, b int) bool { return items[a].ListenedAt.After(items[b].ListenedAt) })
		counts := map[string]int{}
		for n := range items {
			items[n].Ordinal = n
			s := items[n].Snapshot
			identity, _ := json.Marshal(struct {
				At                                       int64
				Artist, Title, Release, Recording, Track string
			}{items[n].ListenedAt.Unix(), dedup.NormalizeName(s.Artist), dedup.NormalizeName(s.Title), dedup.NormalizeName(s.Release), s.Recording, s.TrackMBID})
			key := ingest.Digest(identity)
			counts[key]++
			j.Entries = append(j.Entries, Entry{Item: items[n], Key: key + ":" + strconv.Itoa(counts[key])})
		}
		data, err := json.Marshal(items)
		if err != nil {
			return err
		}
		j.Digest = ingest.Digest(data)
		j.Phase = "ready"
		j.Updated = m.clock()
		j.Next = time.Time{}
		if err := m.refresh(ctx, j.Profile, j); err != nil {
			return err
		}
		return saveJob(dir, *j)
	default:
		return ErrRemote
	}
}

// failExport stores only a fixed reason, never upstream text or credentials.
func failExport(dir string, j *Job, reason string) error {
	j.Phase, j.Error = "failed", reason
	j.Next = time.Time{}
	return saveJob(dir, *j)
}

// Cancel abandons only local export preparation; it never deletes anything remotely.
func (m Manager) Cancel(ctx context.Context, p int32, id string) error {
	return m.withProfile(ctx, p, func(dir string) error {
		j, err := readJob(dir)
		if err != nil {
			return err
		}
		if j.ID != id || (j.Phase != "waiting" && j.Phase != "requesting") {
			return ErrChanged
		}
		return failExport(dir, &j, "export_cancelled")
	})
}

// Confirmation binds all eligible rows, never just the current visual filter.
func Confirmation(j Job) string {
	keys := []string{j.ID, j.Account}
	for _, e := range j.Entries {
		if e.Status == "new" {
			keys = append(keys, e.Key)
		}
	}
	data, _ := json.Marshal(keys)
	return ingest.Digest(data)
}

// Update resumes export work or an already confirmed import after an explicit POST.
func (m Manager) Update(ctx context.Context, p int32, token, id, consent string) error {
	return m.withProfile(ctx, p, func(dir string) error {
		j, err := readJob(dir)
		if err != nil {
			return err
		}
		if j.ID != id || j.Profile != p {
			return ErrChanged
		}
		account, err := m.Client.Account(ctx, token)
		if err != nil {
			return err
		}
		if account != j.Account {
			return ErrChanged
		}
		// A lost final response can be retried without reopening or duplicating the completed operation.
		if j.Phase == "complete" {
			if consent == "" || consent == j.Consent {
				return nil
			}
			return ErrChanged
		}
		if j.Phase == "waiting" || j.Phase == "requesting" {
			if m.clock().Before(j.Next) {
				return nil
			}
			return m.exportStep(ctx, dir, token, &j)
		}
		if j.Phase != "ready" && j.Phase != "importing" {
			return ErrChanged
		}
		if err := m.refresh(ctx, p, &j); err != nil {
			return err
		}
		c, err := choices(dir, j.Account)
		if err != nil {
			return err
		}
		applyChoices(&j, c)
		if j.Phase == "ready" {
			if m.clock().Sub(j.Updated) > 30*time.Minute || consent == "" || consent != Confirmation(j) {
				return ErrChanged
			}
			j.Consent = consent
			j.Total = 0
			j.Done = 0
			for _, e := range j.Entries {
				if e.Status == "new" {
					j.Total++
				}
			}
			j.Phase = "importing"
			if err := saveJob(dir, j); err != nil {
				return err
			}
		} else if consent != "" && consent != j.Consent {
			return ErrChanged
		}
		for start := 0; start < len(j.Entries); start += 200 {
			if err := ctx.Err(); err != nil {
				return err
			}
			var items []ingest.Item
			var positions []int
			for n := start; n < min(start+200, len(j.Entries)); n++ {
				if j.Entries[n].Status == "new" {
					items = append(items, j.Entries[n].Item)
					positions = append(positions, n)
				}
			}
			if len(items) == 0 {
				continue
			}
			results, err := m.Store.AdmitOccurrence(ctx, ingest.Batch{ProfileID: p, Source: ingest.ShadowSourceFile, Operation: "import", FileFormat: "listenbrainz", FileDigest: j.Digest, ReceivedAt: m.clock(), Reconcile: true, Items: items})
			if err != nil {
				return err
			}
			if len(results) != len(items) {
				return errors.New("incomplete reconciliation admission")
			}
			j.Done += len(results)
			for n, r := range results {
				e := &j.Entries[positions[n]]
				e.Receipt = r.ReceiptID
				e.Status = "received"
				if r.ReceiptID == "" {
					e.Status = r.Decision
				}
			}
			if err := saveJob(dir, j); err != nil {
				return err
			}
		}
		j.Phase = "complete"
		return saveJob(dir, j)
	})
}

// Exclude remembers reversible choices durably and never mutates remote or local listens.
func (m Manager) Exclude(ctx context.Context, p int32, id string, keys []string, restore bool) error {
	return m.withProfile(ctx, p, func(dir string) error {
		j, err := readJob(dir)
		if err != nil {
			return err
		}
		if j.ID != id || (j.Phase != "ready" && j.Phase != "complete") {
			return ErrChanged
		}
		c, err := choices(dir, j.Account)
		if err != nil {
			return err
		}
		allowed := map[string]bool{}
		for _, e := range j.Entries {
			allowed[e.Key] = true
		}
		if len(keys) == 0 || len(keys) > 50 {
			return ErrChanged
		}
		for _, key := range keys {
			if !allowed[key] {
				return ErrChanged
			}
			if restore {
				delete(c.Keys, key)
			} else {
				c.Keys[key] = true
			}
		}
		if err := WriteJSON(accountFile(dir, j.Account), c); err != nil {
			return err
		}
		// Reviewing a selection renews the snapshot without changing its identity.
		j.Updated = m.clock()
		if restore && j.Phase == "complete" {
			j.Phase = "ready"
			j.Consent = ""
		}
		return saveJob(dir, j)
	})
}

// withProfile checks existence again after acquiring the same lock as profile deletion.
func (m Manager) withProfile(ctx context.Context, p int32, fn func(string) error) error {
	return WithProfile(ctx, m.Root, p, func(dir string) error {
		if err := m.Store.ReconciliationProfileExists(ctx, p); err != nil {
			return err
		}
		return fn(dir)
	})
}

// ClearExclusions restores remembered choices even when upstream edits removed their old fingerprints.
func (m Manager) ClearExclusions(ctx context.Context, p int32, id string) error {
	return m.withProfile(ctx, p, func(dir string) error {
		j, err := readJob(dir)
		if err != nil {
			return err
		}
		if j.ID != id || (j.Phase != "ready" && j.Phase != "complete") {
			return ErrChanged
		}
		if err := WriteJSON(accountFile(dir, j.Account), Choices{Version: 1, Keys: map[string]bool{}}); err != nil {
			return err
		}
		j.Updated = m.clock()
		if j.Phase == "complete" {
			j.Phase = "ready"
			j.Consent = ""
		}
		return saveJob(dir, j)
	})
}
