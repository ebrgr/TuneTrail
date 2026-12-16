// Package extras holds the pure rules of the ISSUE-367 views: the genre flow, the
// listening phases and the origins tile map. It reads no database and draws nothing,
// so the Rewind cards (internal/card) and the HTML pages share one implementation.
package extras

import "strings"

// Other is the family of every genre outside the fixed table.
const Other = "other"

// familyWords maps a word found in a lower-case genre name to its family. The table is
// fixed in code (no configuration, decision-019); unknown genres fall into Other.
// Order matters: the first family whose word appears in the genre wins.
var familyWords = []struct{ family, word string }{
	{"brazilian", "mpb"}, {"brazilian", "bossa"}, {"brazilian", "samba"}, {"brazilian", "sertanejo"}, {"brazilian", "forró"},
	{"brazilian", "forro"}, {"brazilian", "axé"}, {"brazilian", "pagode"}, {"brazilian", "brazil"}, {"brazilian", "brasil"},
	{"brazilian", "funk carioca"}, {"brazilian", "baile funk"}, {"brazilian", "tropicália"}, {"brazilian", "tropicalia"},
	{"hiphop", "hip hop"}, {"hiphop", "hip-hop"}, {"hiphop", "rap"}, {"hiphop", "trap"}, {"hiphop", "grime"}, {"hiphop", "drill"},
	{"jazz", "jazz"}, {"jazz", "bop"}, {"jazz", "swing"}, {"jazz", "funk"}, {"jazz", "soul"}, {"jazz", "r&b"}, {"jazz", "rhythm and blues"},
	{"jazz", "blues"}, {"jazz", "gospel"},
	{"electronic", "electro"}, {"electronic", "house"}, {"electronic", "techno"}, {"electronic", "trance"}, {"electronic", "ambient"},
	{"electronic", "synthwave"}, {"electronic", "drum and bass"}, {"electronic", "dubstep"}, {"electronic", "edm"}, {"electronic", "idm"},
	{"electronic", "downtempo"}, {"electronic", "eletrônica"}, {"electronic", "dance"}, {"electronic", "breakbeat"}, {"electronic", "garage"},
	{"metal", "metal"}, {"metal", "hardcore"}, {"metal", "grindcore"},
	{"rock", "rock"}, {"rock", "punk"}, {"rock", "grunge"}, {"rock", "shoegaze"}, {"rock", "emo"}, {"rock", "indie"}, {"rock", "new wave"},
	{"rock", "alternative"}, {"rock", "post-"},
	{"pop", "pop"}, {"pop", "k-pop"}, {"pop", "j-pop"}, {"pop", "disco"},
	{"folk", "folk"}, {"folk", "country"}, {"folk", "singer-songwriter"}, {"folk", "americana"}, {"folk", "bluegrass"}, {"folk", "acoustic"},
	{"folk", "choral"},
	{"latin", "latin"}, {"latin", "reggaeton"}, {"latin", "salsa"}, {"latin", "cumbia"}, {"latin", "bachata"}, {"latin", "tango"},
	{"latin", "reggae"}, {"latin", "ska"}, {"latin", "dancehall"},
	{"classical", "classical"}, {"classical", "baroque"}, {"classical", "opera"}, {"classical", "orchestral"}, {"classical", "symphon"},
	{"classical", "soundtrack"}, {"classical", "score"},
}

// exactFamilies settles names whose words would match the wrong family.
var exactFamilies = map[string]string{
	"trip hop": "electronic", "trip-hop": "electronic", "boom bap": "hiphop", "dancehall": "latin",
}

// Family returns the family key of a genre value (already lower-cased and trimmed by
// the store); the empty string and unknown names map to Other.
func Family(genre string) string {
	genre = strings.ToLower(strings.TrimSpace(genre))
	if family, ok := exactFamilies[genre]; ok {
		return family
	}
	// The last word is the head of a compound name ("blues rock", "indie pop",
	// "dance-pop"), so it is tried before the whole name.
	words := strings.FieldsFunc(genre, func(r rune) bool { return r == ' ' || r == '-' })
	if len(words) > 1 {
		if family := matchFamily(words[len(words)-1]); family != Other {
			return family
		}
	}
	return matchFamily(genre)
}

func matchFamily(name string) string {
	for _, entry := range familyWords {
		if strings.Contains(name, entry.word) {
			return entry.family
		}
	}
	return Other
}
