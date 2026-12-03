package ingest

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Literal metadata rules (ISSUE-193). A profile owner may replace one exact value, or remove one prefix
// or suffix, from the title, the artist or the album of the listens their players send. The received
// snapshot is never rewritten: a rule produces a Normalization stored next to the receipt.

// The fields a rule may change.
const (
	FieldTitle   = "title"
	FieldArtist  = "artist"
	FieldRelease = "release"
)

// The operations of a rule. The first three are literal; Regex reads the pattern as a Go (RE2) regular
// expression, which runs in linear time, and replaces every match (ISSUE-137, decision-024).
const (
	Replace      = "replace"
	RemovePrefix = "prefix"
	RemoveSuffix = "suffix"
	Regex        = "regex"
)

// compiled caches the expressions of regex rules, so a rule is compiled once per pattern (ISSUE-137).
var compiled sync.Map

// expression returns the compiled pattern of a regex rule, or nil when it does not compile.
func expression(pattern string) *regexp.Regexp {
	if cached, ok := compiled.Load(pattern); ok {
		return cached.(*regexp.Regexp)
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil
	}
	compiled.Store(pattern, re)
	return re
}

// Limits of the rules of one profile, enforced by the server. Lengths count characters.
const (
	MaxRules          = 50
	MaxRuleText       = 200
	MaxRuleClientText = 200
)

// Rule is one literal correction. Client limits it to the receipts of that player or client, compared
// exactly; empty means every origin. Revision counts the edits of the definition.
type Rule struct {
	ID, Revision                 int64
	Field, Operation             string
	Pattern, Replacement, Client string
	Active                       bool
}

// Valid reports whether the definition respects the limits and the literal operations.
func (r Rule) Valid() bool {
	text := func(value string, limit int) bool {
		return utf8.ValidString(value) && strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= limit &&
			!strings.ContainsFunc(value, unicode.IsControl)
	}
	if r.Field != FieldTitle && r.Field != FieldArtist && r.Field != FieldRelease {
		return false
	}
	if !text(r.Pattern, MaxRuleText) || r.Client != "" && !text(r.Client, MaxRuleClientText) {
		return false
	}
	switch r.Operation {
	case Replace:
		return text(r.Replacement, MaxRuleText) && r.Replacement != r.Pattern
	case RemovePrefix, RemoveSuffix:
		return r.Replacement == ""
	case Regex:
		// The replacement may be empty, to remove the match. An expression that matches the empty text
		// would insert the replacement everywhere, so it is refused (ISSUE-137). Validation compiles without
		// caching, so patterns typed in refused forms do not stay in memory.
		re, err := regexp.Compile(r.Pattern)
		return err == nil && !re.MatchString("") && (r.Replacement == "" || text(r.Replacement, MaxRuleText))
	}
	return false
}

// apply runs the rule on one filled value. matched is false when the value does not satisfy it, and
// ignored is true when the result would leave the field empty or with spaces only.
func (r Rule) apply(value string) (result string, matched, ignored bool) {
	switch r.Operation {
	case Replace:
		if value != r.Pattern {
			return value, false, false
		}
		result = r.Replacement
	case RemovePrefix:
		rest, ok := strings.CutPrefix(value, r.Pattern)
		if !ok || r.Pattern == "" {
			return value, false, false
		}
		result = rest
	case RemoveSuffix:
		rest, ok := strings.CutSuffix(value, r.Pattern)
		if !ok || r.Pattern == "" {
			return value, false, false
		}
		result = rest
	case Regex:
		// Every match is replaced by the literal replacement ($ is not expanded), and spaces left at the
		// ends are trimmed, so " (Remastered 2011)" needs no leading-space care (ISSUE-137).
		re := expression(r.Pattern)
		if re == nil || !re.MatchString(value) {
			return value, false, false
		}
		result = strings.TrimSpace(re.ReplaceAllLiteralString(value, r.Replacement))
		if result == value {
			return value, false, false
		}
	default:
		return value, false, false
	}
	if strings.TrimSpace(result) == "" {
		return value, true, true
	}
	return result, true, false
}

// RuleStep reports one rule that matched a receipt, in the order it ran. Ignored means that every
// match would have emptied a field, so the rule changed nothing.
type RuleStep struct {
	Rule    Rule
	Ignored bool
}

// Normalization is the recorded result of the rules for one receipt. It holds only the text that
// changed. Artists maps each received artist name to its corrected form, which keeps the artist field,
// the list of names and the names bound to identifiers aligned. Rules lists the [ID, revision] pairs.
type Normalization struct {
	Title   string            `json:"title,omitempty"`
	Release string            `json:"release,omitempty"`
	Artists map[string]string `json:"artists,omitempty"`
	Rules   [][2]int64        `json:"rules"`
}

// Apply returns the snapshot as the catalog, the duplicate check and the metadata lookups read it.
// Identifiers are never touched, and the receiver's lists are copied before any change.
func (n Normalization) Apply(s Snapshot) Snapshot {
	if n.Title != "" {
		s.Title = n.Title
	}
	if n.Release != "" {
		s.Release = n.Release
	}
	if len(n.Artists) == 0 {
		return s
	}
	correct := func(name *string) {
		if corrected, ok := n.Artists[*name]; ok {
			*name = corrected
		}
	}
	correct(&s.Artist)
	s.ArtistNames = slices.Clone(s.ArtistNames)
	for i := range s.ArtistNames {
		correct(&s.ArtistNames[i])
	}
	s.ArtistMbidMappings = slices.Clone(s.ArtistMbidMappings)
	for i := range s.ArtistMbidMappings {
		correct(&s.ArtistMbidMappings[i].Name)
	}
	return s
}

// Normalized is the outcome of running the rules on one received snapshot.
type Normalized struct {
	// Result is nil when no text changed.
	Result *Normalization
	Steps  []RuleStep
	// ArtistConflict reports artist changes dropped because they would merge two received names that
	// carry identifiers. TooLarge reports a whole result dropped for exceeding the receipt limit.
	ArtistConflict, TooLarge bool
}

// receivedArtistNames lists every text that names an artist, in first-seen order.
func receivedArtistNames(s Snapshot) []string {
	names := append([]string{s.Artist}, s.ArtistNames...)
	for _, mapping := range s.ArtistMbidMappings {
		names = append(names, mapping.Name)
	}
	var distinct []string
	for _, name := range names {
		if strings.TrimSpace(name) != "" && !slices.Contains(distinct, name) {
			distinct = append(distinct, name)
		}
	}
	return distinct
}

// artistKey compares names the way identifier positions do.
func artistKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// distinctArtists counts the different artists a list of names stands for.
func distinctArtists(names []string) int {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		seen[artistKey(name)] = true
	}
	return len(seen)
}

// mergesIdentifiers reports whether the corrected snapshot would lose which artist an identifier names:
// listed credits become one while any identifier is bound, or two names with different identifiers
// become the same text.
func mergesIdentifiers(received, corrected Snapshot) bool {
	filled := func(id string) bool { return id != "" }
	bound := slices.ContainsFunc(received.ArtistMBIDs, filled) || slices.ContainsFunc(received.MappedArtistMBIDs, filled) ||
		slices.ContainsFunc(received.ArtistMbidMappings, func(m ArtistMapping) bool { return m.MBID != "" })
	if !bound {
		return false
	}
	if distinctArtists(corrected.ArtistCreditNames()) < distinctArtists(received.ArtistCreditNames()) {
		return true
	}
	for i, first := range received.ArtistMbidMappings {
		for j := i + 1; j < len(received.ArtistMbidMappings); j++ {
			second := received.ArtistMbidMappings[j]
			if !strings.EqualFold(first.MBID, second.MBID) && artistKey(first.Name) != artistKey(second.Name) &&
				artistKey(corrected.ArtistMbidMappings[i].Name) == artistKey(corrected.ArtistMbidMappings[j].Name) {
				return true
			}
		}
	}
	return false
}

// outgrows reports a corrected snapshot that is both longer than the received one and over the limit.
func outgrows(received, corrected Snapshot) bool {
	before, errBefore := json.Marshal(received)
	after, errAfter := json.Marshal(corrected)
	return errBefore != nil || errAfter != nil || len(after) > MaxItemBytes && len(after) > len(before)
}

// Normalize runs the rules in the given order, each one on the result of the previous. A blank field is
// absent and no rule fills it. The artist field, each listed name and each name bound to an identifier
// are separate values, so one artist rule runs on all of them. The caller passes the rules to consider.
func Normalize(s Snapshot, rules []Rule) Normalized {
	var out Normalized
	names := receivedArtistNames(s)
	current := slices.Clone(names)
	title, release := s.Title, s.Release
	var artistSteps []int
	for _, rule := range rules {
		if rule.Client != "" && rule.Client != s.Client {
			continue
		}
		var values []*string
		switch rule.Field {
		case FieldTitle:
			values = []*string{&title}
		case FieldRelease:
			values = []*string{&release}
		case FieldArtist:
			for i := range current {
				values = append(values, &current[i])
			}
		}
		var matched, changed bool
		for _, value := range values {
			if strings.TrimSpace(*value) == "" {
				continue
			}
			result, hit, ignored := rule.apply(*value)
			matched = matched || hit
			if hit && !ignored {
				*value, changed = result, true
			}
		}
		if !matched {
			continue
		}
		if changed && rule.Field == FieldArtist {
			artistSteps = append(artistSteps, len(out.Steps))
		}
		out.Steps = append(out.Steps, RuleStep{Rule: rule, Ignored: !changed})
	}
	result := Normalization{}
	for i, name := range names {
		if current[i] != name {
			if result.Artists == nil {
				result.Artists = make(map[string]string)
			}
			result.Artists[name] = current[i]
		}
	}
	// Identifiers keep their meaning: artist changes that would blur them are dropped as a whole.
	if mergesIdentifiers(s, result.Apply(s)) {
		out.ArtistConflict, result.Artists = true, nil
		for _, i := range artistSteps {
			out.Steps[i].Ignored = true
		}
	}
	if title != s.Title {
		result.Title = title
	}
	if release != s.Release {
		result.Release = release
	}
	if result.Title == "" && result.Release == "" && result.Artists == nil {
		return out
	}
	for _, step := range out.Steps {
		if !step.Ignored {
			result.Rules = append(result.Rules, [2]int64{step.Rule.ID, step.Rule.Revision})
		}
	}
	// A longer replacement repeated over many names must not outgrow the receipt it corrects.
	if outgrows(s, result.Apply(s)) {
		out.TooLarge = true
		for i := range out.Steps {
			out.Steps[i].Ignored = true
		}
		return out
	}
	out.Result = &result
	return out
}
