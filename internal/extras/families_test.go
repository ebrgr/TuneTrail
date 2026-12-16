package extras

import "testing"

// TestFamily367 pins the family of common genre names, including the ones whose words
// overlap (dancehall/dance, garage rock/garage, trip hop/hip hop, ska punk/ska).
func TestFamily367(t *testing.T) {
	for genre, want := range map[string]string{
		"mpb": "brazilian", "bossa nova": "brazilian", "samba": "brazilian", "funk carioca": "brazilian", "sertanejo": "brazilian",
		"hip hop": "hiphop", "trap": "hiphop", "boom bap": "hiphop", "trip hop": "electronic",
		"jazz": "jazz", "neo soul": "jazz", "funk": "jazz", "r&b": "jazz", "blues rock": "rock",
		"house": "electronic", "synthwave": "electronic", "uk garage": "electronic", "dance-pop": "pop",
		"garage rock": "rock", "indie rock": "rock", "post-punk": "rock", "shoegaze": "rock", "ska punk": "rock",
		"heavy metal": "metal", "pop": "pop", "k-pop": "pop", "synth-pop": "pop", "indie pop": "pop",
		"folk": "folk", "country": "folk", "reggaeton": "latin", "dancehall": "latin", "reggae": "latin", "ska": "latin",
		"classical": "classical", "soundtrack": "classical", "": Other, "polka": Other, " Samba ": "brazilian",
	} {
		if got := Family(genre); got != want {
			t.Errorf("Family(%q) = %q, want %q", genre, got, want)
		}
	}
}
