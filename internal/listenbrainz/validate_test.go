package listenbrainz

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestValidateSubmitContract compares api.py:54 and api_tools.py:162-405 at f332f815.
func TestValidateSubmitContract(t *testing.T) {
	now := time.Unix(1700000100, 0)
	valid := `{"listen_type":"single","payload":[{"listened_at":1700000000,"track_metadata":{"artist_name":"Fictional artist","track_name":"Fictional song"}}]}`
	for _, tc := range []struct{ name, raw, message string }{
		{"empty", `{"listen_type":"import","payload":[]}`, "does not contain any listens"},
		{"kind", strings.Replace(valid, `"single"`, `"other"`, 1), "valid listen_type"},
		{"zero", strings.Replace(valid, `1700000000`, `0`, 1), "too low"},
		{"future boundary", strings.Replace(valid, `1700000000`, `1700003700`, 1), "too high"},
		{"missing timestamp", strings.Replace(valid, `"listened_at":1700000000,`, "", 1), "must contain the key listened_at"},
		{"blank artist", strings.Replace(valid, `Fictional artist`, `  `, 1), "field track_metadata.artist_name is empty"},
		{"null metadata", `{"listen_type":"single","payload":[{"listened_at":1700000000,"track_metadata":null}]}`, "must be an object"},
		{"trailing", valid + `{}`, "trailing data"},
		{"unicode null", strings.Replace(valid, `Fictional song`, `bad\u0000name`, 1), "null characters"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateSubmit([]byte(tc.raw), now)
			require.ErrorContains(t, err, tc.message)
		})
	}
	for _, info := range []string{`"tags":[1]`, `"tags":"tag"`, `"tags":["` + strings.Repeat("x", 65) + `"]`, `"duration":0`, `"duration":2073601`, `"duration":180,"duration_ms":180000`, `"duration_played":"unknown"`, `"recording_mbid":"not-a-uuid"`, `"artist_mbids":[123]`} {
		raw := strings.Replace(valid, `"track_name":"Fictional song"`, `"track_name":"Fictional song","additional_info":{`+info+`}`, 1)
		_, err := ValidateSubmit([]byte(raw), now)
		require.Error(t, err, info)
	}
	normalized, err := ValidateSubmit([]byte(strings.Replace(valid, `"track_name":"Fictional song"`, `"track_name":"  Fictional song ","additional_info":{"duration":"180.9","artist_mbids":[""]}`, 1)), now)
	require.NoError(t, err)
	var request struct {
		Payload []LbzSubmitListenPayload `json:"payload"`
	}
	require.NoError(t, json.Unmarshal(normalized, &request))
	require.Equal(t, "Fictional song", request.Payload[0].TrackMeta.TrackName)
	require.EqualValues(t, 180, request.Payload[0].TrackMeta.AdditionalInfo.Duration)
	require.Equal(t, []string{""}, request.Payload[0].TrackMeta.AdditionalInfo.ArtistMBIDs)
}

// TestMSIDOptionalMetadata proves the HTTP adapter keeps NULL/absent distinct from present empty release/tracknumber.
func TestMSIDOptionalMetadata(t *testing.T) {
	ids := make([]string, 0)
	for _, raw := range []string{
		`{"artist_name":"Artist","track_name":"Song"}`,
		`{"artist_name":"Artist","track_name":"Song","release_name":null,"additional_info":{"tracknumber":null}}`,
		`{"artist_name":"Artist","track_name":"Song","release_name":""}`,
		`{"artist_name":"Artist","track_name":"Song","additional_info":{"tracknumber":""}}`,
	} {
		var meta LbzTrackMeta
		require.NoError(t, json.Unmarshal([]byte(raw), &meta))
		ids = append(ids, RecordingMSID(meta.RecordingMSIDInput()).String())
	}
	require.Equal(t, ids[0], ids[1])
	require.NotEqual(t, ids[0], ids[2])
	require.NotEqual(t, ids[0], ids[3])
	require.NotEqual(t, ids[2], ids[3])
	var seconds, millis LbzTrackMeta
	require.NoError(t, json.Unmarshal([]byte(`{"artist_name":"Artist","track_name":"Song","additional_info":{"duration":180}}`), &seconds))
	require.NoError(t, json.Unmarshal([]byte(`{"artist_name":"Artist","track_name":"Song","additional_info":{"duration_ms":180999}}`), &millis))
	require.Equal(t, RecordingMSID(seconds.RecordingMSIDInput()), RecordingMSID(millis.RecordingMSIDInput()))
}
