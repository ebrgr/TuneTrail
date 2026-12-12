package listenbrainz

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// MSIDNamespaceV1 identifies TuneTrail's v1 normalization and tuple encoding.
// Changing normalization or encoding requires a new namespace; existing MSIDs must remain stable.
const MSIDNamespaceV1 = "99cd567d-43e0-59da-81df-dfc0f6da557e"

// MSIDInput preserves absent/null optional values separately from present empty strings.
// Duration is normalized to whole seconds by the caller, as in the upstream submission key.
type MSIDInput struct {
	Recording    string
	ArtistCredit string
	Release      *string
	TrackNumber  *string
	Duration     *int64
}

// RecordingMSID derives a portable UUID v5 without database or process state.
func RecordingMSID(input MSIDInput) uuid.UUID {
	normalize := func(s string) string { return cases.Lower(language.Und).String(strings.TrimSpace(s)) }
	optional := func(s *string) any {
		if s == nil {
			return nil
		}
		return normalize(*s)
	}
	// A JSON array frames every component unambiguously, including NULL and empty strings.
	data, err := json.Marshal([]any{normalize(input.Recording), normalize(input.ArtistCredit), optional(input.Release), optional(input.TrackNumber), input.Duration})
	if err != nil {
		panic("MSID tuple contains only JSON scalar values")
	}
	return uuid.NewSHA1(uuid.MustParse(MSIDNamespaceV1), data)
}
