package cfg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStructuredLogging314 covers default, TOML/environment precedence and restart-only persistence.
func TestStructuredLogging314(t *testing.T) {
	for _, tc := range []struct {
		name, file, env string
		want            bool
	}{
		{name: "default"}, {name: "toml", file: "structured = true", want: true},
		{name: "environment", env: "true", want: true}, {name: "override", file: "structured = true", env: "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.file != "" {
				if err := os.WriteFile(filepath.Join(dir, "conf.toml"), []byte("schema_version = 1\n[logging]\n"+tc.file+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			env := map[string]string{CONFIG_DIR_ENV: dir, ENABLE_STRUCTURED_LOGGING_ENV: tc.env}
			reader := &envReader{getenv: func(k string) string { return env[k] }}
			_, effective, err := prepareTOML(reader)
			if err != nil {
				t.Fatal(err)
			}
			loaded, err := loadConfig(func(k string) string {
				if v, ok := effective[k]; ok {
					return v
				}
				v, _ := reader.get(k)
				return v
			}, "test")
			if err != nil {
				t.Fatal(err)
			}
			if loaded.structuredLogging != tc.want || managedFromConfig(loaded)[ENABLE_STRUCTURED_LOGGING_ENV] != map[bool]string{true: "true", false: "false"}[tc.want] {
				t.Fatal("startup mismatch")
			}
		})
	}
	s, path := testSettingsStore(t, "", nil)
	snap, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	after, err := s.Save(context.Background(), snap.Revision, map[string]string{ENABLE_STRUCTURED_LOGGING_ENV: "true"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "structured = true") || !after.RestartRequired || after.Active[ENABLE_STRUCTURED_LOGGING_ENV] != "false" {
		t.Fatal("restart-only setting was not preserved")
	}
	if _, err = s.Save(context.Background(), after.Revision, map[string]string{ENABLE_STRUCTURED_LOGGING_ENV: "invalid"}); !errors.Is(err, ErrInvalidSettings) {
		t.Fatal("invalid boolean accepted")
	}
}

// TestCompositePriorityOverride314 prevents changes to one priority while another is environment-owned.
func TestCompositePriorityOverride314(t *testing.T) {
	s, _ := testSettingsStore(t, "", map[string]string{"TUNETRAIL_ENRICHMENT_MUSICBRAINZ_PRIORITY": "150"})
	snap, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Save(context.Background(), snap.Revision, map[string]string{"TUNETRAIL_ENRICHMENT_NAVIDROME_PRIORITY": "300"})
	if !errors.Is(err, ErrSettingsOverridden) {
		t.Fatalf("partial override bypass: %v", err)
	}
}

// TestLateCompositeOverride314 checks an unchanged member again just before the atomic rename.
func TestLateCompositeOverride314(t *testing.T) {
	env := map[string]string{}
	s, path := testSettingsStore(t, "schema_version=1\n", env)
	snap, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	s.beforePublish = func() error { env["TUNETRAIL_ENRICHMENT_MUSICBRAINZ_PRIORITY"] = "150"; return nil }
	_, err = s.Save(context.Background(), snap.Revision, map[string]string{"TUNETRAIL_ENRICHMENT_NAVIDROME_PRIORITY": "300"})
	if !errors.Is(err, ErrSettingsOverridden) {
		t.Fatalf("late composite override: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "schema_version=1\n" {
		t.Fatal("late override changed file")
	}
}

// TestStructuredOverrideFile314 retains existing aliases and file-based locks for the new TOML key.
func TestStructuredOverrideFile314(t *testing.T) {
	path := filepath.Join(t.TempDir(), "structured")
	if err := os.WriteFile(path, []byte("true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, env := range []map[string]string{{"TUNETRAIL_ENABLE_STRUCTURED_LOGGING": "true"}, {ENABLE_STRUCTURED_LOGGING_ENV + "_FILE": path}} {
		s, _ := testSettingsStore(t, "schema_version=1\n[logging]\nstructured=false\n", env)
		snap, err := s.Read(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if snap.Effective[ENABLE_STRUCTURED_LOGGING_ENV] != "true" {
			t.Fatal("override ignored")
		}
		_, err = s.Save(context.Background(), snap.Revision, map[string]string{ENABLE_STRUCTURED_LOGGING_ENV: "false"})
		if !errors.Is(err, ErrSettingsOverridden) {
			t.Fatal("override was editable")
		}
	}
}
