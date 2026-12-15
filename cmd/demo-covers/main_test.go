package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	xwebp "golang.org/x/image/webp"
)

// TestWriteProducesDecodableDeterministicCover checks the cache layout and that covers differ per id.
func TestWriteProducesDecodableDeterministicCover(t *testing.T) {
	dir := t.TempDir()
	a := uuid.MustParse("aaaaaaaa-1111-4111-8111-111111111111")
	b := uuid.MustParse("bbbbbbbb-2222-4222-8222-222222222222")
	for _, id := range []uuid.UUID{a, b} {
		if err := write(dir, id); err != nil {
			t.Fatal(err)
		}
	}
	read := func(id uuid.UUID) []byte {
		path := filepath.Join(dir, id.String()[:2], id.String(), "source.webp")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		file, _ := os.Open(path)
		defer file.Close()
		img, err := xwebp.Decode(file)
		if err != nil || img.Bounds().Dx() != coverSize {
			t.Fatalf("cover is not a %dpx WebP: %v", coverSize, err)
		}
		return data
	}
	if string(read(a)) == string(read(b)) {
		t.Fatal("different ids must produce different covers")
	}
}
