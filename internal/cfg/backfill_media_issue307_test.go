package cfg

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The startup backfills stay on without the variable and accept both prefixes (ISSUE-307).
func TestBackfillMediaOnStartup307(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		want, fails bool
	}{
		{name: "unset", want: true},
		{name: "TUNETRAIL_BACKFILL_MEDIA_ON_STARTUP", value: "false"},
		{name: "KOITO_BACKFILL_MEDIA_ON_STARTUP", value: "FALSE"},
		{name: "TUNETRAIL_BACKFILL_MEDIA_ON_STARTUP", value: "true", want: true},
		{name: "TUNETRAIL_BACKFILL_MEDIA_ON_STARTUP", value: "no", fails: true},
	} {
		reader, err := scanEnvironment(func(k string) string {
			if k == tc.name {
				return tc.value
			}
			return ""
		})
		require.NoError(t, err)
		loaded, err := loadConfig(func(k string) string {
			value, _ := reader.get(k)
			return value
		}, "test")
		if tc.fails {
			require.ErrorContains(t, err, "TUNETRAIL_BACKFILL_MEDIA_ON_STARTUP")
			continue
		}
		require.NoError(t, err)
		require.Equal(t, tc.want, loaded.backfillMedia, "%s=%s", tc.name, tc.value)
	}
}
