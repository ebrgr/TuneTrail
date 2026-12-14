package listenbrainz

import (
	"encoding/json"
	"regexp"
	"strings"
)

// commaArtistDelimiter matches the separators between names in a comma-joined credit.
var commaArtistDelimiter = regexp.MustCompile(`\s*,\s*`)

// optionalStrings is a hint field: any shape other than a list of strings is
// discarded, so a listen accepted before the field was read is never rejected (ISSUE-299).
type optionalStrings []string

// UnmarshalJSON keeps a well-formed string list and ignores everything else.
func (s *optionalStrings) UnmarshalJSON(data []byte) error {
	var values []string
	if json.Unmarshal(data, &values) != nil {
		values = nil
	}
	*s = values
	return nil
}

// InferArtistNamesFromSpotifyIDs splits a comma-joined artist credit only when
// exactly one Spotify artist ID exists per name, so a credit like "Tyler, The
// Creator" stays whole. It never splits blindly.
func InferArtistNamesFromSpotifyIDs(artist string, ids []string) []string {
	if len(ids) < 2 {
		return nil
	}
	parts := commaArtistDelimiter.Split(artist, -1)
	if len(parts) != len(ids) {
		return nil
	}
	names := make([]string, 0, len(parts))
	for _, part := range parts {
		name := strings.TrimSpace(part)
		if name == "" {
			return nil
		}
		names = append(names, name)
	}
	return names
}

// InferredArtistNames prefers the explicit artist_names list and only falls back
// to splitting the comma-joined artist_name when Spotify artist IDs confirm it.
func (m LbzTrackMeta) InferredArtistNames() []string {
	if len(m.AdditionalInfo.ArtistNames) > 0 {
		return m.AdditionalInfo.ArtistNames
	}
	return InferArtistNamesFromSpotifyIDs(m.ArtistName, m.AdditionalInfo.SpotifyArtistIDs)
}
