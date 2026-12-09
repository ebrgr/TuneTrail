package card

import (
	"context"
	"errors"
	"image"
	"os"

	"github.com/ebrgr/TuneTrail/imagecache"
	"github.com/ebrgr/TuneTrail/internal/imagepipeline"
	"github.com/google/uuid"
)

// CachedCover reads a cover from the local image cache only: it derives the size from
// the stored source when needed and never downloads. A missing or unreadable file
// yields nil (the placeholder); a busy image pipeline fails the card, so that a
// temporary condition never changes what the image shows.
func CachedCover(ctx context.Context, id uuid.UUID, size int) (image.Image, error) {
	variant := imagecache.ImageSizeLarge
	if size <= imagecache.ImageSizeMedium.Width() {
		variant = imagecache.ImageSizeMedium
	}
	var cover image.Image
	info, err := imagecache.GetImageContext(ctx, id, variant.String()+".webp")
	if err == nil {
		var file *os.File
		if file, err = os.Open(info.Path); err == nil {
			defer file.Close()
			err = imagepipeline.WithDecoded(ctx, file, func(img image.Image) error { cover = img; return nil })
		}
	}
	if err != nil {
		if errors.Is(err, imagepipeline.ErrBusy) || ctx.Err() != nil {
			return nil, errors.Join(err, ctx.Err())
		}
		return nil, nil
	}
	return cover, nil
}
