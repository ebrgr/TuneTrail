package card

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"

	"github.com/ebrgr/TuneTrail/imagecache"
	"github.com/ebrgr/TuneTrail/internal/cfg"
	"github.com/google/uuid"
)

// TestCachedCover099 reads covers from the local cache only: no download, nil when absent.
func TestCachedCover099(t *testing.T) {
	dir := t.TempDir()
	if err := cfg.Load(func(key string) string {
		if key == "TUNETRAIL_CONFIG_DIR" {
			return dir
		}
		return ""
	}, "test"); err != nil {
		t.Fatal(err)
	}
	src := image.NewRGBA(image.Rect(0, 0, 800, 800))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{200, 40, 40, 255}), image.Point{}, draw.Src)
	var data bytes.Buffer
	if err := png.Encode(&data, src); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	if err := imagecache.SaveImage(id, &data); err != nil {
		t.Fatal(err)
	}
	for size, want := range map[int]int{136: 300, 380: 640} {
		img, err := CachedCover(context.Background(), id, size)
		if err != nil || img == nil || img.Bounds().Dx() != want {
			t.Fatalf("size %d: %v %v", size, img, err)
		}
	}
	if img, err := CachedCover(context.Background(), uuid.New(), 136); img != nil || err != nil {
		t.Fatal("a missing cover must use the placeholder", err)
	}
}
