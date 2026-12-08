package engine

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ebrgr/TuneTrail/internal/cfg"
	"github.com/ebrgr/TuneTrail/internal/logger"
	"github.com/rs/zerolog"
)

// TestInitLoggerFeedsBuffer checks that startup leaves filtering to the zerolog global level and
// copies each line as JSON into the memory buffer (ISSUE-294). The configuration is loaded once per
// test binary, so the expectations follow it; both console formats are covered in internal/logger.
func TestInitLoggerFeedsBuffer(t *testing.T) {
	level, saved := zerolog.GlobalLevel(), *logger.Get()
	t.Cleanup(func() {
		logger.SetBaseLevel(level)
		*logger.Get() = saved
	})
	dir := t.TempDir()
	var out bytes.Buffer
	l, _, err := initLogger(func(key string) string {
		if key == cfg.CONFIG_DIR_ENV {
			return dir
		}
		return ""
	}, "test", &out)
	if err != nil {
		t.Fatal(err)
	}
	if l.GetLevel() != zerolog.TraceLevel || zerolog.GlobalLevel() != zerolog.Level(cfg.LogLevel()) {
		t.Fatalf("logger=%v global=%v configured=%d", l.GetLevel(), zerolog.GlobalLevel(), cfg.LogLevel())
	}
	l.Trace().Msg("issue294 trace")
	l.Error().Msg("issue294 visible")

	var buffered strings.Builder
	for _, entry := range logger.Recent().Snapshot() {
		buffered.Write(entry.Line)
	}
	if strings.Contains(out.String(), "issue294 trace") || strings.Contains(buffered.String(), "issue294 trace") {
		t.Fatal("configured level not applied")
	}
	if !strings.Contains(out.String(), "issue294 visible") || !strings.Contains(buffered.String(), `"message":"issue294 visible"`) {
		t.Fatalf("line missing; output: %q", out.String())
	}
}
