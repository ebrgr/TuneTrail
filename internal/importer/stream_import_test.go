package importer_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/cfg"
	"github.com/ebrgr/TuneTrail/internal/db/sqlite"
	"github.com/ebrgr/TuneTrail/internal/importer"
	"github.com/ebrgr/TuneTrail/internal/ingest"
	"github.com/ebrgr/TuneTrail/internal/mbz"
	"github.com/ebrgr/TuneTrail/internal/testfixtures"
	"github.com/stretchr/testify/require"
)

// ISSUE-298: Spotify, Last.fm and Maloja stream their JSON. These tests pin the
// observable contract (file digest, absolute ordinals, ignored rows, all-or-nothing
// refusal) with a golden recorded by the pre-streaming decoder.

// recordingStore delegates to a real SQLite store and keeps a copy of every admitted page.
type recordingStore struct {
	*sqlite.Sqlite
	batches []ingest.Batch
	results []ingest.Result
	discard bool // measurements must not retain the pages they admit
}

func (r *recordingStore) AdmitOccurrence(ctx context.Context, batch ingest.Batch) ([]ingest.Result, error) {
	if r.discard {
		return r.Sqlite.AdmitOccurrence(ctx, batch)
	}
	copied := batch
	copied.Items = slices.Clone(batch.Items)
	r.batches = append(r.batches, copied)
	results, err := r.Sqlite.AdmitOccurrence(ctx, batch)
	r.results = append(r.results, results...)
	return results, err
}

// freshStore opens an empty SQLite database in the shared test config directory.
func freshStore(t *testing.T) *recordingStore {
	t.Helper()
	dir := cfg.ConfigDir()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, entry := range entries {
		require.NoError(t, os.RemoveAll(filepath.Join(dir, entry.Name())))
	}
	store, err := sqlite.New()
	require.NoError(t, err)
	t.Cleanup(func() { store.Close(context.Background()) })
	testfixtures.Profile(t, store, 1, "default", "Default", 1)
	return &recordingStore{Sqlite: store}
}

// upload runs one file through the public upload path used by the admin UI.
func upload(t *testing.T, store importer.UploadStore, format, path string) (importer.Result, error) {
	t.Helper()
	return importer.Upload(t.Context(), store, &mbz.MbzErrorCaller{}, 1, format, path)
}

// normalized strips the values that vary between runs (admission clock, local zone).
func normalized(batches []ingest.Batch) []ingest.Batch {
	out := slices.Clone(batches)
	for i := range out {
		out[i].ReceivedAt = time.Time{}
		out[i].Items = slices.Clone(out[i].Items)
		for j := range out[i].Items {
			out[i].Items[j].ListenedAt = out[i].Items[j].ListenedAt.UTC()
			out[i].Items[j].Snapshot.MBIDDeclaredAt = ""
		}
	}
	return out
}

type streamGolden struct {
	Batches []ingest.Batch
	Result  importer.Result
}

// formerInMemoryLimit is the ceiling of the decoder that loaded the whole file.
const formerInMemoryLimit = 32 << 20

var streamFormats = []string{"spotify", "lastfm", "maloja"}

func fixture(format string) string { return filepath.Join("testdata", "stream", format+".json") }

// TestStreamedImportsMatchRecordedGolden compares digest, ordinals, snapshots and
// counters against a golden recorded with the decoder that loaded the whole file.
// Set UPDATE_STREAM_GOLDEN=1 only to re-record it from a trusted implementation.
func TestStreamedImportsMatchRecordedGolden(t *testing.T) {
	for _, format := range streamFormats {
		t.Run(format, func(t *testing.T) {
			store := freshStore(t)
			result, err := upload(t, store, format, fixture(format))
			require.NoError(t, err)
			got := streamGolden{Batches: normalized(store.batches), Result: result}
			goldenPath := filepath.Join("testdata", "stream", format+".golden.json")
			if os.Getenv("UPDATE_STREAM_GOLDEN") == "1" {
				data, err := json.MarshalIndent(got, "", " ")
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(goldenPath, data, 0o600))
			}
			data, err := os.ReadFile(goldenPath)
			require.NoError(t, err)
			var want streamGolden
			require.NoError(t, json.Unmarshal(data, &want))
			wantJSON, _ := json.Marshal(want)
			gotJSON, _ := json.Marshal(got)
			require.JSONEq(t, string(wantJSON), string(gotJSON))
			require.NotEmpty(t, want.Batches)
		})
	}
}

// TestReplayOfFileImportedBeforeStreaming seeds the receipts the old decoder wrote
// for each fixture and checks that importing the same bytes again admits nothing new.
func TestReplayOfFileImportedBeforeStreaming(t *testing.T) {
	for _, format := range streamFormats {
		t.Run(format, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", "stream", format+".golden.json"))
			require.NoError(t, err)
			var old streamGolden
			require.NoError(t, json.Unmarshal(data, &old))
			store := freshStore(t)
			admitted := 0
			for _, batch := range old.Batches {
				batch.ReceivedAt = time.Now()
				for i := range batch.Items {
					if batch.Items[i].Snapshot.MBIDSource != "" {
						batch.Items[i].Snapshot.MBIDDeclaredAt = batch.ReceivedAt.UTC().Format(time.RFC3339Nano)
					}
				}
				_, err := store.Sqlite.AdmitOccurrence(t.Context(), batch)
				require.NoError(t, err)
				admitted += len(batch.Items)
			}
			require.Positive(t, admitted)
			store.results = nil
			_, err = upload(t, store, format, fixture(format))
			require.NoError(t, err)
			require.Len(t, store.results, admitted)
			for _, receipt := range store.results {
				require.True(t, receipt.Replay, "every receipt of the earlier import is a replay")
			}
		})
	}
}

// writeFile writes a generated document into a temp dir and returns its path.
func writeFile(t *testing.T, name, doc string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(doc), 0o600))
	return path
}

// TestStreamedImportsRefuseBadFilesBeforeWriting keeps the all-or-nothing contract:
// invalid JSON, an unreadable Spotify timestamp or a structural limit anywhere in the
// file refuses it before the first receipt is written.
func TestStreamedImportsRefuseBadFilesBeforeWriting(t *testing.T) {
	good := `{"ts":"2024-01-02T03:04:05Z","reason_end":"trackdone","master_metadata_track_name":"T","master_metadata_album_artist_name":"A"}`
	deep := strings.Repeat("[", 100) + strings.Repeat("]", 100)
	manyEmpty := "{}" + strings.Repeat(",{}", importer.MaxImportItems)
	cases := []struct{ name, format, doc, want string }{
		{"spotify truncated", "spotify", "[" + good + "," + good + `,{"ts":`, ""},
		{"spotify bad timestamp late", "spotify", "[" + good + `,{"ts":"yesterday","reason_end":"trackdone"}]`, ""},
		{"spotify not an array", "spotify", `{"a":1}`, "JSON array"},
		{"spotify item not object", "spotify", "[" + good + ",7]", ""},
		{"spotify extra document", "spotify", "[" + good + "] []", "extra JSON document"},
		{"spotify too deep", "spotify", "[" + good + `,{"x":` + deep + `}]`, "depth limit"},
		{"spotify too many items", "spotify", "[" + manyEmpty + "]", "too many import items"},
		{"lastfm truncated", "lastfm", `[{"track":[{"name":"x"}`, ""},
		{"lastfm page not object", "lastfm", `[{"track":[]},3]`, ""},
		{"lastfm track not array", "lastfm", `[{"track":{"a":1}}]`, "JSON array"},
		{"lastfm too many tracks", "lastfm", `[{"track":[` + manyEmpty + `]}]`, "too many import items"},
		{"lastfm too many pages", "lastfm", "[" + strings.Repeat(`{},`, importer.MaxImportItems) + "{}]", "too many import items"},
		{"maloja truncated", "maloja", `{"scrobbles":[{"time":1`, ""},
		{"maloja bad time", "maloja", `{"scrobbles":[{"time":1,"track":{"artists":["A"],"title":"T"}},{"time":"x"}]}`, ""},
		{"maloja not object", "maloja", `[]`, ""},
		{"maloja too many", "maloja", `{"scrobbles":[` + manyEmpty + `]}`, "too many import items"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := freshStore(t)
			result, err := upload(t, store, tc.format, writeFile(t, "in.json", tc.doc))
			require.ErrorIs(t, err, importer.ErrInvalidFile)
			if tc.want != "" {
				require.ErrorContains(t, err, tc.want)
			}
			require.Empty(t, store.batches, "a refused file writes nothing")
			require.Zero(t, result.Processed, "a refused file reads no row")
		})
	}
}

// TestStreamedImportAboveOldCeiling imports a Spotify file larger than the former
// 32 MiB limit; padded rows are skipped cheaply so the receipts stay few.
func TestStreamedImportAboveOldCeiling(t *testing.T) {
	var doc strings.Builder
	pad := strings.Repeat("x", 1000)
	doc.WriteByte('[')
	skipped := 0
	for doc.Len() < formerInMemoryLimit+(2<<20) {
		fmt.Fprintf(&doc, `{"ts":"2024-01-02T03:04:05Z","reason_end":"fwdbtn","pad":%q},`, pad)
		skipped++
	}
	for i := 0; i < 3; i++ {
		fmt.Fprintf(&doc, `{"ts":"2024-01-03T03:04:0%dZ","reason_end":"trackdone","master_metadata_track_name":"T%d","master_metadata_album_artist_name":"A"}`, i, i)
		if i < 2 {
			doc.WriteByte(',')
		}
	}
	doc.WriteByte(']')
	require.Greater(t, int64(doc.Len()), int64(formerInMemoryLimit))
	store := freshStore(t)
	result, err := upload(t, store, "spotify", writeFile(t, "big.json", doc.String()))
	require.NoError(t, err)
	require.Equal(t, skipped+3, result.Processed)
	require.Equal(t, skipped, result.NotTrackDone)
	require.Equal(t, 3, result.Imported+result.Pending)
	var ordinals []int
	for _, batch := range store.batches {
		for _, item := range batch.Items {
			ordinals = append(ordinals, item.Ordinal)
		}
	}
	require.Equal(t, []int{skipped, skipped + 1, skipped + 2}, ordinals, "ordinals stay absolute across skipped rows")
}

// TestMeasureStreamedHeap reports peak heap while importing a large synthetic Spotify
// history (ISSUE-298). It is a manual measurement: TUNETRAIL_MEASURE_ITEMS=200000 go test -run TestMeasureStreamedHeap -v.
func TestMeasureStreamedHeap(t *testing.T) {
	var items int
	if _, err := fmt.Sscan(os.Getenv("TUNETRAIL_MEASURE_ITEMS"), &items); err != nil || items <= 0 {
		t.Skip("set TUNETRAIL_MEASURE_ITEMS to run the heap measurement")
	}
	path := filepath.Join(t.TempDir(), "history.json")
	file, err := os.Create(path)
	require.NoError(t, err)
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	file.WriteString("[")
	for i := 0; i < items; i++ {
		if i > 0 {
			file.WriteString(",")
		}
		fmt.Fprintf(file, `{"ts":%q,"platform":"ios","ms_played":200000,"conn_country":"BR","ip_addr":"203.0.113.7","master_metadata_track_name":"Track %d","master_metadata_album_artist_name":"Artist %d","master_metadata_album_album_name":"Album %d","spotify_track_uri":"spotify:track:%022d","episode_name":null,"reason_start":"trackdone","reason_end":"trackdone","shuffle":false,"skipped":false,"offline":false,"incognito_mode":false}`,
			start.Add(time.Duration(i)*time.Minute).Format(time.RFC3339), i, i%900, i%1500, i)
	}
	file.WriteString("]")
	require.NoError(t, file.Close())
	info, err := os.Stat(path)
	require.NoError(t, err)

	store := freshStore(t)
	store.discard = true
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	var peak atomic.Uint64
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			if m.HeapAlloc > peak.Load() {
				peak.Store(m.HeapAlloc)
			}
			select {
			case <-done:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()
	began := time.Now()
	result, err := upload(t, store, "spotify", path)
	elapsed := time.Since(began)
	close(done)
	<-stopped
	require.NoError(t, err)
	t.Logf("MEASURE file=%.1f MiB items=%d baseline_heap=%.1f MiB peak_heap=%.1f MiB elapsed=%s imported=%d pending=%d dup=%d",
		float64(info.Size())/(1<<20), items, float64(base.HeapAlloc)/(1<<20), float64(peak.Load())/(1<<20), elapsed.Round(time.Second), result.Imported, result.Pending, result.Duplicates)
}
