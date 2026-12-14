package db

import (
	"context"

	"github.com/google/uuid"
)

// ImageRecord is the stored cover of one artist or album (ISSUE-308). Image keeps the column
// text, so a conditional replacement can compare it exactly; both fields are empty for NULL.
type ImageRecord struct {
	Image  string
	Source string
}

// ImageRefetchStore serves the administrative missing-image list and the per-item lookup. The
// kind is "artist" or "album".
type ImageRefetchStore interface {
	ImageRecord(ctx context.Context, kind string, id int32) (ImageRecord, error)
	// CountWithoutImages counts the items without an image whose ID is greater than after.
	CountWithoutImages(ctx context.Context, kind string, after int32) (int64, error)
	// ReplaceFetchedImage stores a looked-up image only while the item still holds old and that
	// cover is replaceable: none, or one with a web address. It reports whether it wrote.
	ReplaceFetchedImage(ctx context.Context, kind string, id int32, old string, image uuid.UUID, source string) (bool, error)
}
