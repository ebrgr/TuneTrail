package cfg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStructuredEnvironmentCompatibility314 preserves permissive startup values with and without TOML.
func TestStructuredEnvironmentCompatibility314(t *testing.T) {
	for _, value := range []string{"true", "TRUE", "True", "tRuE", "false", "FALSE", "1", "yes", ""} {
		t.Run(value, func(t *testing.T) {
			want := strings.EqualFold(value, "true")
			loaded, err := loadConfig(func(key string) string {
				if key == ENABLE_STRUCTURED_LOGGING_ENV {
					return value
				}
				return ""
			}, "test")
			if err != nil || loaded.structuredLogging != want {
				t.Fatalf("legacy startup: want %t, error %v", want, err)
			}
			if value == "" {
				return
			} // An empty direct variable is absent, not an override of TOML.
			for _, present := range []bool{false, true} {
				for _, source := range []string{"TUNETRAIL_ENABLE_STRUCTURED_LOGGING", ENABLE_STRUCTURED_LOGGING_ENV, ENABLE_STRUCTURED_LOGGING_ENV + "_FILE"} {
					dir := t.TempDir()
					if present {
						if err := os.WriteFile(filepath.Join(dir, "conf.toml"), []byte("schema_version=1\n[logging]\nstructured=true\n"), 0600); err != nil {
							t.Fatal(err)
						}
					}
					env := map[string]string{CONFIG_DIR_ENV: dir, source: value}
					if strings.HasSuffix(source, "_FILE") {
						file := filepath.Join(dir, "switch")
						if err := os.WriteFile(file, []byte(value+"\n"), 0600); err != nil {
							t.Fatal(err)
						}
						env[source] = file
					}
					reader := &envReader{getenv: func(key string) string { return env[key] }}
					_, effective, err := prepareTOML(reader)
					if err != nil {
						t.Fatalf("source %s, TOML %t: %v", source, present, err)
					}
					loaded, err = loadConfig(func(key string) string {
						if v, ok := effective[key]; ok {
							return v
						}
						v, _ := reader.get(key)
						return v
					}, "test")
					if err != nil || loaded.structuredLogging != want {
						t.Fatalf("source %s, TOML %t: want %t, error %v", source, present, want, err)
					}
					store := newSettingsStore(filepath.Join(dir, "conf.toml"), reader.getenv, managedFromConfig(loaded))
					state, err := store.Read(context.Background())
					if err != nil {
						t.Fatal(err)
					}
					if parseBool(state.Effective[ENABLE_STRUCTURED_LOGGING_ENV]) != want || state.Origins[ENABLE_STRUCTURED_LOGGING_ENV] == OriginDefault {
						t.Fatal("snapshot lost normalized override")
					}
				}
			}
		})
	}
}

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
