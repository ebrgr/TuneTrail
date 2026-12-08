package export

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"os"
	"slices"
	"time"

	"github.com/ebrgr/TuneTrail/imagecache"
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/imagepipeline"
	"github.com/ebrgr/TuneTrail/internal/logger"
	"github.com/ebrgr/TuneTrail/internal/models"
)

// A package is a zip holding the version 3 history, the covers of its artists and albums, and a
// manifest written last that gives the size and SHA-256 of every other member (ISSUE-103).
const (
	PackageFormat       = "tunetrail-package"
	PackageVersion      = 1
	PackageManifestFile = "manifest.json"
	PackageHistoryFile  = "tunetrail.json"

	// Kinds of the catalog items a package image belongs to.
	PackageArtist = "artist"
	PackageAlbum  = "album"
)

// MaxPackageImageBytes and MaxPackageImages bound the covers of one package on both sides, so an
// exported package stays within the 512 MiB upload limit and is always accepted back. Covers beyond
// them are left out. They are variables only so tests can reach the limit.
var (
	MaxPackageImageBytes int64 = 384 << 20
	MaxPackageImages           = 100000
)

// packageDownloadBudget bounds the time spent fetching covers that were never viewed here.
const packageDownloadBudget = 2 * time.Minute

type PackageManifest struct {
	Format  string         `json:"format"`
	Version int            `json:"version"`
	History PackageFile    `json:"history"`
	Images  []PackageImage `json:"images"`
}

type PackageFile struct {
	File   string `json:"file"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// PackageImage links one member to an artist or album by the identifier the history uses for it.
type PackageImage struct {
	Kind string `json:"kind"`
	ID   int32  `json:"id"`
	PackageFile
}

// packageRecorder notes which artists and albums the exported history cites.
type packageRecorder struct {
	db.ExportStore
	cited map[string]map[int32]bool
}

func (r packageRecorder) GetExportPage(ctx context.Context, opts db.GetExportPageOpts) ([]*db.ExportItem, error) {
	items, err := r.ExportStore.GetExportPage(ctx, opts)
	for _, item := range items {
		r.add(PackageAlbum, item.ReleaseID)
		for _, artists := range [][]models.ArtistWithFullAliases{item.Artists, item.ReleaseArtists} {
			for _, artist := range artists {
				r.add(PackageArtist, artist.ID)
			}
		}
	}
	return items, err
}

func (r packageRecorder) add(kind string, id int32) {
	if id > 0 {
		r.cited[kind][id] = true
	}
}

// digest counts and hashes what is written to one member.
type digest struct {
	io.Writer
	hash hash.Hash
	size int64
}

func newDigest(w io.Writer) *digest { return &digest{Writer: w, hash: sha256.New()} }

func (d *digest) Write(p []byte) (int, error) {
	n, err := d.Writer.Write(p)
	d.hash.Write(p[:n])
	d.size += int64(n)
	return n, err
}

func (d *digest) file(name string) PackageFile {
	return PackageFile{File: name, Size: d.size, SHA256: hex.EncodeToString(d.hash.Sum(nil))}
}

// ExportPackage streams the package. The zip directory is written only on success, so an
// interrupted download is not a readable zip.
func ExportPackage(ctx context.Context, profile *models.ListeningProfile, store db.ExportStore, out io.Writer) error {
	archive := zip.NewWriter(checkedWriter{out})
	recorder := packageRecorder{ExportStore: store, cited: map[string]map[int32]bool{PackageArtist: {}, PackageAlbum: {}}}
	member, err := archive.Create(PackageHistoryFile)
	if err != nil {
		return fmt.Errorf("export package: %w", err)
	}
	history := newDigest(member)
	if err := ExportData(ctx, profile, recorder, history); err != nil {
		return err
	}
	manifest := PackageManifest{Format: PackageFormat, Version: PackageVersion, History: history.file(PackageHistoryFile), Images: []PackageImage{}}
	if err := writePackageImages(ctx, archive, store, recorder.cited, &manifest); err != nil {
		return err
	}
	member, err = archive.Create(PackageManifestFile)
	if err != nil {
		return fmt.Errorf("export package: %w", err)
	}
	if err := json.NewEncoder(member).Encode(manifest); err != nil {
		return fmt.Errorf("export package: %w", err)
	}
	if err := archive.Close(); err != nil {
		return fmt.Errorf("export package: %w", err)
	}
	return nil
}

// writePackageImages adds each cited cover once, even when several items share its bytes. A cover
// that cannot be obtained is left out; the history still carries its public address, if any.
func writePackageImages(ctx context.Context, archive *zip.Writer, store db.ExportStore, cited map[string]map[int32]bool, manifest *PackageManifest) error {
	downloads, cancel := context.WithTimeout(ctx, packageDownloadBudget)
	defer cancel()
	written := map[string]bool{}
	var total int64
	missing, over := 0, 0
	for _, kind := range []string{PackageArtist, PackageAlbum} {
		ids := make([]int32, 0, len(cited[kind]))
		for id := range cited[kind] {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		images, err := store.ArchiveImages(ctx, kind, ids)
		if err != nil {
			return fmt.Errorf("export package images: %w", err)
		}
		for _, id := range ids {
			image, ok := images[id]
			if !ok {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			path := imagecache.BuildImagePath(image.Image, imagecache.ImageSizeSource)
			data, err := os.ReadFile(path)
			if os.IsNotExist(err) && image.Source != "" && downloads.Err() == nil {
				// Covers are fetched on first view, so some may not be on disk yet.
				if err = imagecache.DownloadImageContext(downloads, image.Image, image.Source); err == nil {
					data, err = os.ReadFile(path)
				}
			}
			if err != nil || len(data) == 0 || len(data) > imagepipeline.MaxBytes {
				missing++
				continue
			}
			sum := sha256.Sum256(data)
			file := PackageFile{File: "images/" + hex.EncodeToString(sum[:]) + ".webp", Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
			if len(manifest.Images) >= MaxPackageImages || !written[file.File] && total+file.Size > MaxPackageImageBytes {
				over++
				continue
			}
			if !written[file.File] {
				// WebP is already compressed.
				member, err := archive.CreateHeader(&zip.FileHeader{Name: file.File, Method: zip.Store})
				if err != nil {
					return fmt.Errorf("export package: %w", err)
				}
				if _, err := member.Write(data); err != nil {
					return fmt.Errorf("export package: %w", err)
				}
				written[file.File] = true
				total += file.Size
			}
			manifest.Images = append(manifest.Images, PackageImage{Kind: kind, ID: id, PackageFile: file})
		}
	}
	if missing > 0 || over > 0 {
		logger.FromContext(ctx).Warn().Int("missing", missing).Int("over_limit", over).Msg("Export package: some covers were left out")
	}
	return nil
}
