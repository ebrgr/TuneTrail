package ingest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// numbered gives rules the IDs of their place in the list, with revision 1 more than the ID.
func numbered(rules ...Rule) []Rule {
	for i := range rules {
		rules[i].ID, rules[i].Revision = int64(i+1), int64(i+2)
	}
	return rules
}

// corrected runs the rules and returns the snapshot the catalog would read.
func corrected(s Snapshot, rules ...Rule) (Snapshot, Normalized) {
	out := Normalize(s, numbered(rules...))
	if out.Result == nil {
		return s, out
	}
	return out.Result.Apply(s), out
}

func title(operation, pattern, replacement string) Rule {
	return Rule{Field: FieldTitle, Operation: operation, Pattern: pattern, Replacement: replacement}
}

func artist(operation, pattern, replacement string) Rule {
	return Rule{Field: FieldArtist, Operation: operation, Pattern: pattern, Replacement: replacement}
}

func release(operation, pattern, replacement string) Rule {
	return Rule{Field: FieldRelease, Operation: operation, Pattern: pattern, Replacement: replacement}
}

// TestRuleOperationsAreLiteral fixes exact comparison: capitals and spaces count, nothing is an
// expression, and each rule removes at most one occurrence.
func TestRuleOperationsAreLiteral(t *testing.T) {
	for name, test := range map[string]struct {
		received, want string
		rule           Rule
	}{
		"exact":                  {"Song", "Other", title(Replace, "Song", "Other")},
		"exact needs the whole":  {"Song two", "Song two", title(Replace, "Song", "Other")},
		"exact case":             {"song", "song", title(Replace, "Song", "Other")},
		"prefix":                 {"01 - Song", "Song", title(RemovePrefix, "01 - ", "")},
		"prefix not suffix":      {"Song 01 - ", "Song 01 - ", title(RemovePrefix, "01 - ", "")},
		"suffix":                 {"Song [Official Video]", "Song", title(RemoveSuffix, " [Official Video]", "")},
		"suffix keeps the space": {"Song [Official Video]", "Song ", title(RemoveSuffix, "[Official Video]", "")},
		"suffix not prefix":      {"[Live] Song", "[Live] Song", title(RemoveSuffix, "[Live] ", "")},
		"suffix once":            {"Song (x) (x)", "Song (x)", title(RemoveSuffix, " (x)", "")},
		"not an expression":      {"Song abc", "Song abc", title(RemoveSuffix, " .*", "")},
		"expression text":        {"Song .*", "Song", title(RemoveSuffix, " .*", "")},
	} {
		got, _ := corrected(Snapshot{Title: test.received}, test.rule)
		require.Equal(t, test.want, got.Title, name)
	}
}

// TestRuleOrderAndOverlap chains each rule on the previous result, so the order of overlapping rules
// changes the outcome.
func TestRuleOrderAndOverlap(t *testing.T) {
	strip := title(RemoveSuffix, " [Official Video]", "")
	rename := title(Replace, "Song", "Song (Original)")
	got, out := corrected(Snapshot{Title: "Song [Official Video]"}, strip, rename)
	require.Equal(t, "Song (Original)", got.Title)
	require.Equal(t, [][2]int64{{1, 2}, {2, 3}}, out.Result.Rules)
	require.Len(t, out.Steps, 2)

	got, out = corrected(Snapshot{Title: "Song [Official Video]"}, rename, strip)
	require.Equal(t, "Song", got.Title)
	require.Equal(t, [][2]int64{{2, 3}}, out.Result.Rules)

	// Two suffix rules over the same text: the first consumes it.
	got, _ = corrected(Snapshot{Title: "Song - Remastered"}, title(RemoveSuffix, " - Remastered", ""), title(RemoveSuffix, "ed", ""))
	require.Equal(t, "Song", got.Title)

	// Rules that undo each other change nothing, and nothing is recorded.
	got, out = corrected(Snapshot{Title: "A"}, title(Replace, "A", "B"), title(Replace, "B", "A"))
	require.Equal(t, "A", got.Title)
	require.Nil(t, out.Result)
	require.Len(t, out.Steps, 2)
}

// TestRuleNeverEmptiesAField skips only the application that would leave nothing; later rules continue
// from the value it left.
func TestRuleNeverEmptiesAField(t *testing.T) {
	for _, rule := range []Rule{title(RemovePrefix, "Song", ""), title(RemoveSuffix, "Song", ""), title(RemoveSuffix, "ong", "")} {
		received := "Song"
		if rule.Pattern == "ong" {
			received = " ong"
		}
		got, out := corrected(Snapshot{Title: received}, rule)
		require.Equal(t, received, got.Title, rule.Pattern)
		require.Nil(t, out.Result)
		require.True(t, out.Steps[0].Ignored)
	}
	got, out := corrected(Snapshot{Title: "Intro"}, title(RemovePrefix, "Intro", ""), title(Replace, "Intro", "Opening"))
	require.Equal(t, "Opening", got.Title)
	require.Equal(t, []bool{true, false}, []bool{out.Steps[0].Ignored, out.Steps[1].Ignored})
	require.Equal(t, [][2]int64{{2, 3}}, out.Result.Rules)
}

// TestRuleLeavesAbsentFields never fills a missing or blank album or artist.
func TestRuleLeavesAbsentFields(t *testing.T) {
	for _, absent := range []string{"", "   "} {
		snapshot := Snapshot{Title: "Song", Artist: "Artist", Release: absent}
		got, out := corrected(snapshot, release(Replace, absent, "Album"), release(RemovePrefix, " ", ""))
		require.Equal(t, absent, got.Release)
		require.Nil(t, out.Result)
		require.Empty(t, out.Steps)
	}
	got, out := corrected(Snapshot{Title: "Song", ArtistNames: []string{"Listed"}}, artist(Replace, "", "Someone"))
	require.Empty(t, got.Artist)
	require.Nil(t, out.Result)
}

// TestRuleOriginScope limits a rule to the exact client of the receipt.
func TestRuleOriginScope(t *testing.T) {
	rule := title(Replace, "Song", "Other")
	rule.Client = "Pano"
	for client, want := range map[string]string{"Pano": "Other", "pano": "Song", "Pano 2": "Song", "": "Song"} {
		got, out := corrected(Snapshot{Title: "Song", Client: client}, rule)
		require.Equal(t, want, got.Title, client)
		require.Equal(t, want != "Song", len(out.Steps) == 1, client)
	}
}

// TestArtistRuleCoversEveryArtistText runs one artist rule on the artist field, on each listed name and
// on the names bound to identifiers, which keeps identifiers on the corrected credit. Identifiers and the
// received lists do not change.
func TestArtistRuleCoversEveryArtistText(t *testing.T) {
	received := Snapshot{Title: "Song", Artist: "One - Topic feat. Two - Topic", Release: "Album - Topic",
		ArtistNames: []string{"One - Topic", "Two - Topic"}, ArtistMBIDs: []string{"a", "b"},
		ArtistMbidMappings: []ArtistMapping{{Name: "One - Topic", MBID: "a"}}, Recording: "r", ReleaseMBID: "m", TrackMBID: "t"}
	got, out := corrected(received, artist(RemoveSuffix, " - Topic", ""))
	require.Equal(t, "One - Topic feat. Two", got.Artist, "the joined text is one value of its own")
	require.Equal(t, []string{"One", "Two"}, got.ArtistNames)
	require.Equal(t, []ArtistMapping{{Name: "One", MBID: "a"}}, got.ArtistMbidMappings)
	require.Equal(t, "Album - Topic", got.Release)
	require.Equal(t, []string{"a", "b"}, got.ArtistMBIDs)
	require.Equal(t, []string{"r", "m", "t"}, []string{got.Recording, got.ReleaseMBID, got.TrackMBID})
	require.Equal(t, []string{"One - Topic", "Two - Topic"}, received.ArtistNames)
	require.Equal(t, "One - Topic", received.ArtistMbidMappings[0].Name)
	require.False(t, out.ArtistConflict)
	require.Equal(t, [][2]int64{{1, 2}}, out.Result.Rules)
	require.Empty(t, out.Result.Title)

	// A name that would become empty keeps its text while the others change.
	got, out = corrected(Snapshot{Title: "Song", Artist: "- Topic", ArtistNames: []string{" - Topic", "Two - Topic"}},
		artist(RemoveSuffix, " - Topic", ""))
	require.Equal(t, []string{" - Topic", "Two"}, got.ArtistNames)
	require.False(t, out.Steps[0].Ignored)
}

// TestArtistMergeNeverBlursIdentifiers drops the artist changes, and only them, when two names with
// identifiers would become one. Without identifiers the merge is what the rule asks for.
func TestArtistMergeNeverBlursIdentifiers(t *testing.T) {
	merge := artist(Replace, "Beta", "alpha")
	strip := title(RemoveSuffix, " x", "")
	base := Snapshot{Title: "Song x", Artist: "Beta", ArtistNames: []string{"Alpha", "Beta"}}
	for name, bind := range map[string]func(*Snapshot){
		"declared positions": func(s *Snapshot) { s.ArtistMBIDs = []string{"a", "b"} },
		"one position":       func(s *Snapshot) { s.ArtistMBIDs = []string{"", "b"} },
		"mapped positions":   func(s *Snapshot) { s.MappedArtistMBIDs = []string{"a", ""} },
		"one mapping": func(s *Snapshot) {
			s.ArtistMbidMappings = []ArtistMapping{{Name: "Beta", MBID: "b"}}
		},
		"two mappings": func(s *Snapshot) {
			s.Artist, s.ArtistNames = "Beta", nil
			s.ArtistMbidMappings = []ArtistMapping{{Name: "Alpha", MBID: "a"}, {Name: "Beta", MBID: "b"}}
		},
	} {
		snapshot := base
		bind(&snapshot)
		got, out := corrected(snapshot, merge, strip)
		require.True(t, out.ArtistConflict, name)
		require.Equal(t, snapshot.Artist, got.Artist, name)
		require.Equal(t, snapshot.ArtistNames, got.ArtistNames, name)
		require.Equal(t, snapshot.ArtistMbidMappings, got.ArtistMbidMappings, name)
		require.Equal(t, "Song", got.Title, name)
		require.Equal(t, []bool{true, false}, []bool{out.Steps[0].Ignored, out.Steps[1].Ignored}, name)
		require.Equal(t, [][2]int64{{2, 3}}, out.Result.Rules, name)
	}
	// Alone, the dropped artist change records nothing.
	snapshot := base
	snapshot.ArtistMBIDs = []string{"a", "b"}
	_, out := corrected(snapshot, merge)
	require.Nil(t, out.Result)
	require.True(t, out.ArtistConflict)

	got, out := corrected(base, merge)
	require.False(t, out.ArtistConflict)
	require.Equal(t, []string{"Alpha", "alpha"}, got.ArtistNames)
	// Two spellings of one identifier may meet.
	snapshot = Snapshot{Title: "Song", Artist: "Alpha", ArtistMbidMappings: []ArtistMapping{{Name: "Alpha", MBID: "A"}, {Name: "Beta", MBID: "a"}}}
	_, out = corrected(snapshot, merge)
	require.False(t, out.ArtistConflict)
}

// TestRuleResultStaysWithinTheReceiptLimit drops a result that grows a receipt past its limit.
func TestRuleResultStaysWithinTheReceiptLimit(t *testing.T) {
	long := strings.Repeat("a", MaxRuleText)
	names := make([]string, 80)
	for i := range names {
		names[i] = "b" + strings.Repeat("c", i)
	}
	rules := []Rule{}
	for _, name := range names[:MaxRules] {
		rules = append(rules, artist(Replace, name, long+name))
	}
	got, out := corrected(Snapshot{Title: "Song", Artist: "b", ArtistNames: names}, rules...)
	require.True(t, out.TooLarge)
	require.Nil(t, out.Result)
	require.Equal(t, names, got.ArtistNames)
	for _, step := range out.Steps {
		require.True(t, step.Ignored)
	}
	// An oversized receipt may still be shortened.
	big := Snapshot{Title: "Song x", Artist: strings.Repeat("a", MaxItemBytes)}
	got, out = corrected(big, title(RemoveSuffix, " x", ""))
	require.False(t, out.TooLarge)
	require.Equal(t, "Song", got.Title)
}

// TestRuleValidation fixes the limits and the shape of each operation.
func TestRuleValidation(t *testing.T) {
	longest := strings.Repeat("é", MaxRuleText)
	valid := []Rule{
		title(Replace, longest, longest[2:]), title(RemovePrefix, " x ", ""), artist(RemoveSuffix, ".*", ""),
		release(Replace, "a", " b"), {Field: FieldTitle, Operation: Replace, Pattern: "a", Replacement: "b", Client: strings.Repeat("é", MaxRuleClientText)},
	}
	for _, rule := range valid {
		require.True(t, rule.Valid(), "%+v", rule)
	}
	scoped := func(client string) Rule {
		return Rule{Field: FieldTitle, Operation: RemoveSuffix, Pattern: "a", Client: client}
	}
	invalid := []Rule{
		{Field: "album_artist", Operation: Replace, Pattern: "a", Replacement: "b"},
		title("regex", "a", ""), title(Replace, "", "b"), title(Replace, "  ", "b"), title(Replace, "a", ""), title(Replace, "a", "  "),
		title(Replace, "a", "a"), title(RemovePrefix, "a", "b"), title(RemoveSuffix, "", ""), title(RemoveSuffix, longest+"x", ""),
		title(Replace, "a", longest+"x"), title(RemoveSuffix, "a\nb", ""), title(Replace, "a", "b\x00"), title(RemoveSuffix, "\xff", ""),
		scoped(" "), scoped(strings.Repeat("a", MaxRuleClientText+1)), scoped("a\tb"),
	}
	for _, rule := range invalid {
		require.False(t, rule.Valid(), "%+v", rule)
	}
}
