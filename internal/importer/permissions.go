package importer

import (
	"context"
	"errors"
)

type untrustedImportKey struct{}

// WithUntrustedImport is set by authenticated management adapters, never by file content.
func WithUntrustedImport(ctx context.Context) context.Context {
	return context.WithValue(ctx, untrustedImportKey{}, true)
}

// untrustedImport distinguishes owner uploads from trusted operator/root import jobs.
func untrustedImport(ctx context.Context) bool {
	value, _ := ctx.Value(untrustedImportKey{}).(bool)
	return value
}

type folderImportKey struct{}

// WithFolderImport marks a file taken from the server's import folder, the only way a TuneTrail
// image package is restored (ISSUE-103). Uploads never set it.
func WithFolderImport(ctx context.Context) context.Context {
	return context.WithValue(ctx, folderImportKey{}, true)
}

func folderImport(ctx context.Context) bool {
	value, _ := ctx.Value(folderImportKey{}).(bool)
	return value
}

// ErrPackageUpload explains why an uploaded package is refused before anything is read from it.
var ErrPackageUpload = errors.New("image packages are restored from the server's import folder, not uploaded")
