package cfg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestEnrichmentPrecedenceAndLock exercises defaults, TOML, file and direct overrides.
func TestEnrichmentPrecedenceAndLock(t *testing.T) {
	const key = "TUNETRAIL_ENRICHMENT_NAVIDROME_ENABLED"
	env := map[string]string{}
	store, _ := testSettingsStore(t, "schema_version=1\n[enrichment]\nnavidrome_enabled=false\n", env)
	read := func() SettingsSnapshot {
		t.Helper()
		state, err := store.Read(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	state := read()
	if state.Effective[key] != "false" || state.Origins[key] != OriginTOML || state.Effective["TUNETRAIL_ENRICHMENT_ENABLED"] != "true" {
		t.Fatalf("TOML or default: %+v", state)
	}
	file := filepath.Join(t.TempDir(), "value")
	if err := os.WriteFile(file, []byte("true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	env[key+"_FILE"] = file
	state = read()
	if state.Effective[key] != "true" || state.Origins[key] != OriginFile {
		t.Fatal("file did not override TOML")
	}
	if _, err := store.Save(context.Background(), state.Revision, map[string]string{key: "false"}); !errors.Is(err, ErrSettingsOverridden) {
		t.Fatalf("locked value changed: %v", err)
	}
	env[key] = "false"
	state = read()
	if state.Effective[key] != "false" || state.Origins[key] != OriginEnvironment {
		t.Fatal("direct variable did not override file")
	}
	delete(env, key)
	delete(env, key+"_FILE")
	state = read()
	state, err := store.Save(context.Background(), state.Revision, map[string]string{key: "true"})
	if err != nil || state.Effective[key] != "true" {
		t.Fatalf("save: %v", err)
	}
}

// TestEnrichmentGlobalPreservesIndividualChoices checks the projection into the database mirror.
func TestEnrichmentGlobalPreservesIndividualChoices(t *testing.T) {
	values := copySettings(managedDefaults)
	values["TUNETRAIL_ENRICHMENT_MUSICBRAINZ_ENABLED"] = "false"
	values["TUNETRAIL_ENRICHMENT_ENABLED"] = "false"
	for _, p := range EnrichmentSettings(values) {
		if p.Enabled {
			t.Fatal("global switch did not disable all sources")
		}
	}
	values["TUNETRAIL_ENRICHMENT_ENABLED"] = "true"
	providers := EnrichmentSettings(values)
	if providers[0].Priority != 100 || providers[1].Priority != 150 || providers[2].Priority != 200 {
		t.Fatal("default order was not preserved")
	}
	if !providers[0].Enabled || providers[1].Enabled || !providers[2].Enabled {
		t.Fatal("individual choices not preserved")
	}
}

// TestEnrichmentRejectsEmptyFileOverride prevents a blank _FILE from silently becoming a default.
func TestEnrichmentRejectsEmptyFileOverride(t *testing.T) {
	file := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	store, _ := testSettingsStore(t, "", map[string]string{"TUNETRAIL_ENRICHMENT_ENABLED_FILE": file})
	if _, err := store.Read(context.Background()); !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("empty override accepted: %v", err)
	}
}

// TestEnrichmentRunningSnapshotTracksSuccessfulSynchronization distinguishes live and restart-only settings.
func TestEnrichmentRunningSnapshotTracksSuccessfulSynchronization(t *testing.T) {
	store, _ := testSettingsStore(t, "", nil)
	ctx := context.Background()
	before, err := store.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Save(ctx, before.Revision, map[string]string{"TUNETRAIL_ENRICHMENT_ENABLED": "false"})
	if err != nil {
		t.Fatal(err)
	}
	if !saved.RestartRequired || saved.Active["TUNETRAIL_ENRICHMENT_ENABLED"] != "true" {
		t.Fatal("unsynchronized setting shown as running")
	}
	if err := store.MarkEnrichmentApplied(ctx, saved.Effective); err != nil {
		t.Fatal(err)
	}
	applied, err := store.Read(ctx)
	if err != nil || applied.RestartRequired || applied.Active["TUNETRAIL_ENRICHMENT_ENABLED"] != "false" {
		t.Fatalf("live setting: %+v %v", applied, err)
	}
	saved, err = store.Save(ctx, applied.Revision, map[string]string{"TUNETRAIL_ENRICHMENT_NAVIDROME_RATE": "2"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MarkEnrichmentApplied(ctx, saved.Effective); err != nil {
		t.Fatal(err)
	}
	applied, err = store.Read(ctx)
	if err != nil || !applied.RestartRequired || applied.Active["TUNETRAIL_ENRICHMENT_NAVIDROME_RATE"] != "1" {
		t.Fatal("rate change did not require restart")
	}
}

// TestMusicBrainzEnrichmentRateDefaultAndOverride checks inherited and explicit settings.
func TestMusicBrainzEnrichmentRateDefaultAndOverride(t *testing.T) {
	const key = "TUNETRAIL_ENRICHMENT_MUSICBRAINZ_RATE"
	store, _ := testSettingsStore(t, "schema_version=1\n[musicbrainz]\nurl='http://fixture.example'\nrate_limit=8\n", nil)
	snap, err := store.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Effective[key] != "0" || snap.Effective[MUSICBRAINZ_RATE_LIMIT_ENV] != "8" {
		t.Fatalf("default: %+v", snap.Effective)
	}
	updated, err := store.Save(context.Background(), snap.Revision, map[string]string{key: "3"})
	if err != nil || updated.Effective[key] != "3" {
		t.Fatalf("explicit limit: %v", err)
	}
}

// TestActiveEnrichmentReader212 distinguishes saved values from successfully applied running values.
func TestActiveEnrichmentReader212(t *testing.T) {
	store, _ := testSettingsStore(t, "", nil)
	state, err := store.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Save(t.Context(), state.Revision, map[string]string{"TUNETRAIL_ENRICHMENT_ENABLED": "false"})
	if err != nil {
		t.Fatal(err)
	}
	enabled, err := store.ActiveEnrichmentEnabled(t.Context())
	if err != nil || !enabled {
		t.Fatal("saved settings changed active reader", err)
	}
	if err := store.MarkEnrichmentApplied(t.Context(), saved.Effective); err != nil {
		t.Fatal(err)
	}
	enabled, err = store.ActiveEnrichmentEnabled(t.Context())
	if err != nil || enabled {
		t.Fatal("applied setting missing", err)
	}
}
