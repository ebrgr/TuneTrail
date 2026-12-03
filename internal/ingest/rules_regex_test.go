package ingest

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The expressions the guide suggests for remaster and deluxe editions (ISSUE-137).
const (
	remasterTitle = `(?i)\s+-\s+(\d{4}\s+)?remaster(ed)?(\s+\d{4})?(\s+version)?$`
	remasterParen = `(?i)\s*[(\[](\d{4}\s+)?remaster(ed)?(\s+\d{4})?(\s+version)?[)\]]$`
	editionAlbum  = `(?i)\s*[(\[][^)\]]*(remaster|deluxe)[^)\]]*[)\]]$`
)

// TestRegexRuleRemovesVariableSuffixes checks that one expression covers every year and spelling, and that
// text without the edition is left alone.
func TestRegexRuleRemovesVariableSuffixes(t *testing.T) {
	for received, want := range map[string]string{
		"Here Comes the Sun - Remastered 2009": "Here Comes the Sun",
		"Here Comes the Sun - 2019 Remaster":   "Here Comes the Sun",
		"Dreams - 2004 Remaster":               "Dreams",
		"Song - Remastered":                    "Song",
		"Song - REMASTERED 2011 Version":       "Song",
		"Remaster Me":                          "Remaster Me",
		"Song - Live":                          "Song - Live",
	} {
		got, _ := corrected(Snapshot{Title: received}, title(Regex, remasterTitle, ""))
		require.Equal(t, want, got.Title, received)
	}
	for received, want := range map[string]string{
		"Song (Remastered 2011)": "Song",
		"Song [2015 Remaster]":   "Song",
		"Song (Live)":            "Song (Live)",
	} {
		got, _ := corrected(Snapshot{Title: received}, title(Regex, remasterParen, ""))
		require.Equal(t, want, got.Title, received)
	}
	for received, want := range map[string]string{
		"Abbey Road (Remastered 2019)":   "Abbey Road",
		"Rumours (Super Deluxe Edition)": "Rumours",
		"Rumours [2004 Remaster]":        "Rumours",
		"Live at Leeds (Deluxe)":         "Live at Leeds",
		"Deluxe Hits":                    "Deluxe Hits",
		"Album (Live)":                   "Album (Live)",
	} {
		got, _ := corrected(Snapshot{Release: received}, release(Regex, editionAlbum, ""))
		require.Equal(t, want, got.Release, received)
	}
}

// TestRegexRuleReplacementIsLiteral checks that the replacement is inserted as typed, without expanding $.
func TestRegexRuleReplacementIsLiteral(t *testing.T) {
	got, out := corrected(Snapshot{Title: "Song feat. A"}, title(Regex, `\s+feat\.\s+(\w+)`, " ($1)"))
	require.Equal(t, "Song ($1)", got.Title)
	require.Len(t, out.Steps, 1)
}

// TestRegexRuleNeverEmptiesAField checks the shared rule that a field never becomes empty.
func TestRegexRuleNeverEmptiesAField(t *testing.T) {
	got, out := corrected(Snapshot{Title: "Remastered"}, title(Regex, `(?i)remastered`, ""))
	require.Equal(t, "Remastered", got.Title)
	require.True(t, out.Steps[0].Ignored)
}

// TestRegexRuleValidation refuses expressions that do not compile or that match the empty text.
func TestRegexRuleValidation(t *testing.T) {
	require.True(t, title(Regex, remasterTitle, "").Valid())
	require.True(t, title(Regex, `x`, "y").Valid())
	require.False(t, title(Regex, `(unclosed`, "").Valid())
	require.False(t, title(Regex, `a*`, "").Valid())
	require.False(t, title(Regex, `^`, "x").Valid())
}
