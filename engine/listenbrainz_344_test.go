package engine

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestListenBrainz344Duration follows submitted metadata through admission, resolution and both histories.
func TestListenBrainz344Duration(t *testing.T) {
	for _, album := range []string{"", "Album"} {
		for _, info := range []string{`{"duration":183}`, `{"duration_ms":183456}`, `{}`} {
			t.Run(album+info, func(t *testing.T) {
				a := newProfileTestApp(t)
				meta := fmt.Sprintf(`{"artist_name":"Artist","track_name":"Song","additional_info":%s`, info)
				if album != "" {
					meta += fmt.Sprintf(`,"release_name":%q`, album)
				}
				meta += "}"
				body := func(kind string) string {
					return fmt.Sprintf(`{"listen_type":%q,"payload":[{"listened_at":1700000000,"track_metadata":%s}]}`, kind, meta)
				}
				ack := a.request("POST", "/apis/listenbrainz/1/submit-listens?return_msid=true", body("playing_now"), "first-key", false)
				require.Equal(t, 200, ack.Code, ack.Body.String())
				var now map[string]any
				require.NoError(t, json.Unmarshal(ack.Body.Bytes(), &now))
				w := a.request("POST", "/apis/listenbrainz/1/submit-listens", body("single"), "first-key", false)
				require.Equal(t, 200, w.Code, w.Body.String())
				wantMS := int64(0)
				if info == `{"duration":183}` {
					wantMS = 183000
				}
				if info == `{"duration_ms":183456}` {
					wantMS = 183456
				}
				// Admission and asynchronous resolution retain the duration in the receipt.
				for _, state := range []string{"received", "accepted"} {
					if state == "accepted" {
						resolveFixtureHistory(t, a)
					}
					var stored int64
					require.NoError(t, a.store.QueryRow(`SELECT coalesce(json_extract(original_snapshot,'$.duration_ms'),0) FROM ingest_events WHERE state=?`, state).Scan(&stored))
					require.Equal(t, wantMS, stored)
				}
				p := getJSON(t, a, "/apis/listenbrainz/1/user/default/listens")["payload"].(map[string]any)
				item := p["listens"].([]any)[0].(map[string]any)
				additional := item["track_metadata"].(map[string]any)["additional_info"].(map[string]any)
				if info == `{}` {
					require.NotContains(t, additional, "duration_ms")
				} else {
					want := 183000
					if info == `{"duration_ms":183456}` {
						want = 183456
					}
					require.EqualValues(t, want, additional["duration_ms"])
				}
				require.Equal(t, now["recording_msid"], item["recording_msid"])
				response := a.request("GET", "/apis/tunetrail/v1/listens?period=all_time", "", "first-key", false)
				require.Equal(t, 200, response.Code)
				var web map[string]any
				require.NoError(t, json.Unmarshal(response.Body.Bytes(), &web))
				rows := web["items"].([]any)
				track := rows[0].(map[string]any)["track"].(map[string]any)
				if info == `{}` {
					require.NotContains(t, track, "duration")
				} else {
					require.EqualValues(t, 183, track["duration"])
				}
			})
		}
	}
}
