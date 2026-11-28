package enrichment

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMusicBrainzMetadataLimitsAndDates keeps voted genres separate from tags and dates.
func TestMusicBrainzMetadataLimitsAndDates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws/2/recording" {
			require.Equal(t, "rid:"+recordingA, r.URL.Query().Get("query"))
			fmt.Fprintf(w, `{"count":1,"recordings":[{"id":%q,"first-release-date":"2001-02"}]}`, recordingA)
			return
		}
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		fmt.Fprintf(w, `{"id":%q,"genres":[{"name":"Rock","count":4},{"name":"Jazz","count":4},{"name":"Folk","count":1}],"tags":[{"name":"Rock","count":5},{"name":"Favorite","count":4},{"name":"Live","count":3},{"name":"Rare","count":2}],"date":"2004-03-01","release-group":{"first-release-date":"2003"},"country":"GB"}`, id)
	}))
	defer server.Close()
	b := &mbCountingBudget{client: server.Client()}
	p := NewMusicBrainz(server.URL, "test", b)
	result := p.Lookup(t.Context(), Request{Chain: ChainMetadata, MetadataTargets: []MetadataTarget{{Entity: "recording", MBID: recordingA}, {Entity: "release", MBID: recordingB}, {Entity: "artist", Name: "A", MBID: mbArtistID}}})
	require.Equal(t, Found, result.Status)
	require.False(t, result.Retryable)
	require.Len(t, result.MetadataOutcomes, 3)
	require.Equal(t, 4, b.calls)
	fields := map[string][]string{}
	for _, d := range result.Declarations {
		fields[d.Entity+"/"+d.Field] = append(fields[d.Entity+"/"+d.Field], d.Value)
	}
	require.Equal(t, []string{"Jazz"}, fields["recording/genre"])
	require.Empty(t, fields["recording/tag"])
	require.Equal(t, []string{"Jazz", "Rock"}, fields["release/genre"])
	require.Equal(t, []string{"Favorite", "Live"}, fields["release/tag"])
	require.Equal(t, []string{"Jazz", "Rock"}, fields["artist/genre"])
	require.Equal(t, []string{"Favorite", "Live"}, fields["artist/tag"])
	require.Equal(t, []string{"2001-02"}, fields["recording/first_recording_date"])
	require.Equal(t, []string{"2004-03-01"}, fields["release/release_date"])
	require.Equal(t, []string{"2003"}, fields["release/first_release_date"])
	require.Equal(t, []string{"GB"}, fields["artist/artist_origin_country"])
}

// TestMusicBrainzMetadataFailures distinguishes terminal absence from retryable failures.
func TestMusicBrainzMetadataFailures(t *testing.T) {
	for _, tc := range []struct {
		status       int
		empty, retry bool
	}{{404, true, false}, {503, false, true}, {429, false, true}} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tc.status) }))
			defer server.Close()
			p := NewMusicBrainz(server.URL, "test", &mbCountingBudget{client: server.Client()})
			got := p.Lookup(t.Context(), Request{Chain: ChainMetadata, MetadataTargets: []MetadataTarget{{Entity: "artist", Name: "A", MBID: mbArtistID}}})
			require.Equal(t, tc.retry, got.Retryable)
			require.Equal(t, tc.empty, len(got.MetadataOutcomes) == 1 && got.MetadataOutcomes[0].Empty)
		})
	}
}

// TestMusicBrainzIncompleteResponseDoesNotMarkAbsence retries malformed partial payloads.
func TestMusicBrainzIncompleteResponseDoesNotMarkAbsence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{}`) }))
	defer server.Close()
	p := NewMusicBrainz(server.URL, "test", &mbCountingBudget{client: server.Client()})
	got := p.Lookup(t.Context(), Request{Chain: ChainMetadata, MetadataTargets: []MetadataTarget{{Entity: "artist", MBID: mbArtistID}}})
	require.True(t, got.Retryable)
	require.Empty(t, got.MetadataOutcomes)
}

// TestMusicBrainzMetadataPartialResponse never takes an earliest date from a truncated list.
func TestMusicBrainzMetadataPartialResponse(t *testing.T) {
	for _, tc := range []struct {
		name         string
		searchStatus int
		searchBody   string
		retry        bool
	}{
		{"unavailable search", 503, "", true},
		{"ambiguous search", 200, `{"count":2,"recordings":[{"id":"` + recordingA + `","first-release-date":"2020"}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/ws/2/recording" {
					w.WriteHeader(tc.searchStatus)
					fmt.Fprint(w, tc.searchBody)
					return
				}
				fmt.Fprintf(w, `{"id":%q,"genres":[{"name":"Rock","count":1}],"releases":[{"date":"2020"}]}`, recordingA)
			}))
			defer server.Close()
			p := NewMusicBrainz(server.URL, "test", &mbCountingBudget{client: server.Client()})
			got := p.Lookup(t.Context(), Request{Chain: ChainMetadata, MetadataTargets: []MetadataTarget{{Entity: "recording", MBID: recordingA}}})
			require.Equal(t, tc.retry, got.Retryable)
			if tc.retry {
				require.Empty(t, got.Declarations)
			} else {
				require.Len(t, got.Declarations, 1)
				require.Equal(t, "genre", got.Declarations[0].Field)
				require.Len(t, got.MetadataOutcomes, 1)
				require.False(t, got.MetadataOutcomes[0].Empty)
			}
		})
	}
}

// TestMusicBrainzPartialEntityFailure retains the independently completed result.
func TestMusicBrainzPartialEntityFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/artist/") {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, `{"id":%q,"date":"2000-03"}`, recordingB)
	}))
	defer server.Close()
	p := NewMusicBrainz(server.URL, "test", &mbCountingBudget{client: server.Client()})
	got := p.Lookup(t.Context(), Request{Chain: ChainMetadata, MetadataTargets: []MetadataTarget{{Entity: "release", MBID: recordingB}, {Entity: "artist", MBID: mbArtistID}}})
	require.Equal(t, Found, got.Status)
	require.True(t, got.Retryable)
	require.Len(t, got.Declarations, 1)
	require.Equal(t, "2000-03", got.Declarations[0].Value)
	require.Len(t, got.MetadataOutcomes, 1)
	require.Equal(t, "release", got.MetadataOutcomes[0].Target.Entity)
}

// TestMusicBrainzReleaseGroupLookup binds the group's date to the known release.
func TestMusicBrainzReleaseGroupLookup(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/ws/2/release-group/"+recordingB, r.URL.Path)
		fmt.Fprintf(w, `{"id":%q,"first-release-date":"1987-03"}`, recordingB)
	}))
	defer server.Close()
	p := NewMusicBrainz(server.URL, "test", &mbCountingBudget{client: server.Client()})
	got := p.Lookup(t.Context(), Request{Chain: ChainMetadata, MetadataTargets: []MetadataTarget{{Entity: "release-group", MBID: recordingB}}})
	require.Len(t, got.Declarations, 1)
	require.Equal(t, "release", got.Declarations[0].Entity)
	require.Equal(t, "first_release_date", got.Declarations[0].Field)
	require.Equal(t, "1987-03", got.Declarations[0].Value)
}

// TestMusicBrainzReleaseRejectsConflictingGroup retains only the independently bound edition.
func TestMusicBrainzReleaseRejectsConflictingGroup(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"id":%q,"date":"2004","release-group":{"id":%q,"first-release-date":"1999"}}`, recordingA, recordingB)
	}))
	defer server.Close()
	p := NewMusicBrainz(server.URL, "test", &mbCountingBudget{client: server.Client()})
	got := p.Lookup(t.Context(), Request{Chain: ChainMetadata, MetadataTargets: []MetadataTarget{{Entity: "release", MBID: recordingA, GroupMBID: mbArtistID}}})
	require.Len(t, got.Declarations, 1)
	require.Equal(t, "release_date", got.Declarations[0].Field)
	require.Equal(t, "2004", got.Declarations[0].Value)
}

// TestMusicBrainzMetadataBudgetBoundsPerWork avoids monopolizing the shared queue.
func TestMusicBrainzMetadataBudgetBoundsPerWork(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		fmt.Fprintf(w, `{"id":%q}`, id)
	}))
	defer server.Close()
	b := &mbCountingBudget{client: server.Client()}
	p := NewMusicBrainz(server.URL, "test", b)
	targets := make([]MetadataTarget, 5)
	for i := range targets {
		targets[i] = MetadataTarget{Entity: "artist", MBID: mbArtistID, Name: fmt.Sprint(i)}
	}
	got := p.Lookup(t.Context(), Request{Chain: ChainMetadata, MetadataTargets: targets})
	require.Equal(t, 4, b.calls)
	require.Len(t, got.MetadataOutcomes, 4)
	require.True(t, got.Retryable)
}
