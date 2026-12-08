package cfg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNewsStartupPrecedence covers absent/default, TOML, environment and invalid startup values.
func TestNewsStartupPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name, file, override string
		want                 bool
		origin               Origin
	}{
		{"default", "", "", true, OriginDefault},
		{"toml disabled", "[interface]\nshow_news = false\n", "", false, OriginTOML},
		{"environment disabled", "", "false", false, OriginEnvironment},
		{"environment wins", "[interface]\nshow_news = false\n", "true", true, OriginEnvironment},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.file != "" {
				if err := os.WriteFile(filepath.Join(dir, "conf.toml"), []byte("schema_version = 1\n"+tc.file), 0600); err != nil {
					t.Fatal(err)
				}
			}
			env := map[string]string{CONFIG_DIR_ENV: dir, SHOW_NEWS_ENV: tc.override}
			r := &envReader{getenv: func(k string) string { return env[k] }}
			doc, effective, err := prepareTOML(r)
			if err != nil {
				t.Fatal(err)
			}
			c, err := loadConfig(func(k string) string {
				if v, ok := effective[k]; ok {
					return v
				}
				v, _ := r.get(k)
				return v
			}, "test")
			if err != nil {
				t.Fatal(err)
			}
			if c.showNews != tc.want || doc.Origins[SHOW_NEWS_ENV] != tc.origin || managedFromConfig(c)[SHOW_NEWS_ENV] != map[bool]string{true: "true", false: "false"}[tc.want] {
				t.Fatalf("startup: %+v %v", doc.Origins, c.showNews)
			}
		})
	}
	if _, err := loadConfig(func(k string) string {
		if k == SHOW_NEWS_ENV {
			return "sometimes"
		}
		return ""
	}, "test"); err == nil {
		t.Fatal("invalid environment accepted")
	}
}

// TestNewsSettingsSparseWriteAndRestart ensures an unchanged default is never added to the file.
func TestNewsSettingsSparseWriteAndRestart(t *testing.T) {
	s, path := testSettingsStore(t, "", nil)
	before, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if before.Saved[SHOW_NEWS_ENV] != "true" || before.Origins[SHOW_NEWS_ENV] != OriginDefault {
		t.Fatal("enabled default missing")
	}
	unchanged, err := s.Save(context.Background(), before.Revision, map[string]string{LOG_LEVEL_ENV: "warn"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "show_news") || strings.Contains(string(raw), "[interface]") {
		t.Fatal("unrelated save wrote news default")
	}
	after, err := s.Save(context.Background(), unchanged.Revision, map[string]string{SHOW_NEWS_ENV: "false"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "[interface]\nshow_news = false") || !after.RestartRequired || after.Saved[SHOW_NEWS_ENV] != "false" || after.Active[SHOW_NEWS_ENV] != "true" {
		t.Fatalf("save hot-reloaded or lost TOML: %s %+v", raw, after)
	}
	parsed, err := decodeTOML(raw)
	if err != nil {
		t.Fatal(err)
	}
	values := documentValues(parsed)
	loaded, err := loadConfig(func(k string) string { return values[k] }, "test")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.showNews {
		t.Fatal("restart did not apply saved false")
	}
}

// TestNewsEnvironmentLocksSaving verifies both explicit environment and _FILE origins.
func TestNewsEnvironmentLocksSaving(t *testing.T) {
	file := filepath.Join(t.TempDir(), "switch")
	if err := os.WriteFile(file, []byte("false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, env := range []map[string]string{{SHOW_NEWS_ENV: "false"}, {SHOW_NEWS_ENV + "_FILE": file}} {
		s, _ := testSettingsStore(t, "schema_version = 1\n[interface]\nshow_news = true\n", env)
		state, err := s.Read(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if state.Effective[SHOW_NEWS_ENV] != "false" || (state.Origins[SHOW_NEWS_ENV] != OriginEnvironment && state.Origins[SHOW_NEWS_ENV] != OriginFile) {
			t.Fatal("override ignored")
		}
		if _, err = s.Save(context.Background(), state.Revision, map[string]string{SHOW_NEWS_ENV: "true"}); !errors.Is(err, ErrSettingsOverridden) {
			t.Fatalf("override editable: %v", err)
		}
	}
}
