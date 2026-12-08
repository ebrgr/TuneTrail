package engine

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ebrgr/TuneTrail/imagecache"
	"github.com/ebrgr/TuneTrail/internal/cfg"
	"github.com/ebrgr/TuneTrail/internal/export"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Package round trips between a source and a disposable destination installation (ISSUE-103). The
// test processes share one image cache, so the source cover is deleted before loading the package.

func picture103(t *testing.T, c color.Color) uuid.UUID {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for x := range 32 {
		for y := range 32 {
			img.Set(x, y, c)
		}
	}
	var data bytes.Buffer
	require.NoError(t, png.Encode(&data, img))
	id := uuid.New()
	require.NoError(t, imagecache.SaveImageContext(t.Context(), id, &data))
	t.Cleanup(func() { _ = imagecache.DeleteImage(id) })
	return id
}

// package103 exports a source installation whose artist and album have uploaded covers.
func package103(t *testing.T) (data []byte, covers []uuid.UUID) {
	t.Helper()
	source := sourceApp103(t)
	covers = []uuid.UUID{picture103(t, color.RGBA{200, 0, 0, 255}), picture103(t, color.RGBA{0, 0, 200, 255})}
	require.NoError(t, source.store.Exec(`UPDATE artists SET image=?,image_source='User Upload' WHERE id=1`, covers[0].String()))
	require.NoError(t, source.store.Exec(`UPDATE releases SET image=?,image_source='User Upload' WHERE id=1`, covers[1].String()))
	w := source.request("GET", archivePath103+"export?images=1", "", "", true)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, "application/zip", w.Header().Get("Content-Type"))
	require.Equal(t, 400, source.request("GET", archivePath103+"export?images=1&version=2", "", "", true).Code)
	return w.Body.Bytes(), covers
}

func members103(t *testing.T, data []byte) (map[string][]byte, export.PackageManifest) {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	members := map[string][]byte{}
	for _, f := range reader.File {
		rc, err := f.Open()
		require.NoError(t, err)
		members[f.Name], err = io.ReadAll(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
	}
	var manifest export.PackageManifest
	require.NoError(t, json.Unmarshal(members[export.PackageManifestFile], &manifest))
	return members, manifest
}

func zip103(t *testing.T, members map[string][]byte, extra ...string) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	add := func(name string, data []byte) {
		member, err := w.Create(name)
		require.NoError(t, err)
		_, err = member.Write(data)
		require.NoError(t, err)
	}
	for name, data := range members {
		add(name, data)
	}
	for _, name := range extra {
		add(name, []byte("x"))
	}
	require.NoError(t, w.Close())
	return out.Bytes()
}

// imageIDs103 returns the cover identifiers of the only artist and album of a restored destination.
func imageIDs103(t *testing.T, app *profileTestApp) (ids []string) {
	t.Helper()
	for _, table := range []string{"artists", "releases"} {
		var id, source string
		require.NoError(t, app.store.QueryRow(`SELECT coalesce(image,''),coalesce(image_source,'') FROM `+table).Scan(&id, &source))
		ids = append(ids, id)
	}
	return ids
}

func exists103(id string) bool {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return false
	}
	_, err = os.Stat(imagecache.BuildImagePath(parsed, imagecache.ImageSizeSource))
	return err == nil
}

func TestPackageRoundTrip103(t *testing.T) {
	data, covers := package103(t)
	members, manifest := members103(t, data)
	require.Len(t, manifest.Images, 2)
	require.Len(t, members, 4)
	for _, entry := range manifest.Images {
		sum := sha256.Sum256(members[entry.File])
		require.Equal(t, entry.SHA256, hex.EncodeToString(sum[:]))
	}
	for _, id := range covers {
		require.NoError(t, imagecache.DeleteImage(id))
	}

	target := newProfileTestApp(t)
	import103(t, target, data, 204)
	ids := imageIDs103(t, target)
	for _, id := range ids {
		require.True(t, exists103(id), "cover missing")
		t.Cleanup(func() { _ = imagecache.DeleteImage(uuid.MustParse(id)) })
	}
	listens := count103(t, target, `SELECT count(*) FROM listens`)
	require.Positive(t, listens)

	// Loading again adds nothing, and a missing cover is not invented.
	import103(t, target, data, 204)
	require.Equal(t, ids, imageIDs103(t, target))
	require.Equal(t, listens, count103(t, target, `SELECT count(*) FROM listens`))

	// A cover chosen at the destination stays.
	local := picture103(t, color.RGBA{0, 200, 0, 255})
	require.NoError(t, target.store.Exec(`UPDATE artists SET image=?,image_source='User Upload'`, local.String()))
	before, err := os.ReadFile(imagecache.BuildImagePath(local, imagecache.ImageSizeSource))
	require.NoError(t, err)
	import103(t, target, data, 204)
	require.Equal(t, local.String(), imageIDs103(t, target)[0])
	after, err := os.ReadFile(imagecache.BuildImagePath(local, imagecache.ImageSizeSource))
	require.NoError(t, err)
	require.Equal(t, before, after)

	// An administrator also fills an existing item that has no cover.
	require.NoError(t, target.store.Exec(`UPDATE releases SET image=NULL,image_source=NULL`))
	import103(t, target, data, 204)
	filled := imageIDs103(t, target)[1]
	require.True(t, exists103(filled))
	t.Cleanup(func() { _ = imagecache.DeleteImage(uuid.MustParse(filled)) })
}

// TestPackageOwnerImport103 lets a profile owner fill only the items the upload itself creates.
func TestPackageOwnerImport103(t *testing.T) {
	data, covers := package103(t)
	for _, id := range covers {
		require.NoError(t, imagecache.DeleteImage(id))
	}
	upload := func(target *profileTestApp) {
		cookie, owner := owner160(t, target)
		actor := &profileTestApp{store: target.store, router: target.router, cookie: cookie}
		w := actor.upload(t, "POST", "/apis/web/v1/profiles/"+owner.Slug+"/import", map[string]string{"format": "tunetrail"}, "file", "history.zip", data, true)
		require.Equal(t, 204, w.Code, w.Body.String())
	}
	fresh := newProfileTestApp(t)
	upload(fresh)
	for _, id := range imageIDs103(t, fresh) {
		require.True(t, exists103(id), "owner upload did not restore a new item's cover")
		t.Cleanup(func() { _ = imagecache.DeleteImage(uuid.MustParse(id)) })
	}

	// Items the owner's earlier import created are shared catalog by now: a later upload leaves them.
	shared := newProfileTestApp(t)
	history, _ := members103(t, data)
	cookie, owner := owner160(t, shared)
	actor := &profileTestApp{store: shared.store, router: shared.router, cookie: cookie}
	send := func(name string, content []byte) {
		w := actor.upload(t, "POST", "/apis/web/v1/profiles/"+owner.Slug+"/import", map[string]string{"format": "tunetrail"}, "file", name, content, true)
		require.Equal(t, 204, w.Code, w.Body.String())
	}
	send("history.json", history[export.PackageHistoryFile])
	require.NoError(t, shared.store.Exec(`UPDATE releases SET image=NULL,image_source=NULL`))
	require.NoError(t, shared.store.Exec(`UPDATE artists SET image=NULL,image_source=NULL`))
	send("history.zip", data)
	require.Equal(t, []string{"", ""}, imageIDs103(t, shared), "owner upload changed existing items")
}

// TestPackageRejected103 refuses altered packages before saving anything.
func TestPackageRejected103(t *testing.T) {
	data, _ := package103(t)
	members, manifest := members103(t, data)
	with := func(change func(map[string][]byte, *export.PackageManifest)) []byte {
		altered := map[string][]byte{}
		for name, value := range members {
			altered[name] = value
		}
		_, m := members103(t, data)
		change(altered, &m)
		encoded, err := json.Marshal(m)
		require.NoError(t, err)
		altered[export.PackageManifestFile] = encoded
		return zip103(t, altered)
	}
	file := manifest.Images[0].File
	history := func(files map[string][]byte, m *export.PackageManifest, content []byte) {
		sum := sha256.Sum256(content)
		files[export.PackageHistoryFile] = content
		m.History.Size, m.History.SHA256 = int64(len(content)), hex.EncodeToString(sum[:])
	}
	cases := map[string][]byte{
		"extra member":   zip103(t, members, "notes.txt"),
		"parent path":    zip103(t, members, "../escape"),
		"duplicate name": zip103(t, members, export.PackageHistoryFile),
		"unlisted image": zip103(t, members, "images/"+strings.Repeat("a", 64)+".webp"),
		"image bytes":    with(func(f map[string][]byte, _ *export.PackageManifest) { f[file] = []byte("changed") }),
		"image size":     with(func(_ map[string][]byte, m *export.PackageManifest) { m.Images[0].Size++ }),
		"history bytes": with(func(f map[string][]byte, _ *export.PackageManifest) {
			f[export.PackageHistoryFile] = append(f[export.PackageHistoryFile], ' ')
		}),
		"repeated owner":  with(func(_ map[string][]byte, m *export.PackageManifest) { m.Images = append(m.Images, m.Images[0]) }),
		"unknown version": with(func(_ map[string][]byte, m *export.PackageManifest) { m.Version = 2 }),
		"old history": with(func(f map[string][]byte, m *export.PackageManifest) {
			old := bytes.Replace(f[export.PackageHistoryFile], []byte(`"version": "3"`), []byte(`"version": "1"`), 1)
			require.NotEqual(t, f[export.PackageHistoryFile], old)
			history(f, m, old)
		}),
		"not a zip": []byte("PK\x03\x04 truncated"),
	}
	for name, altered := range cases {
		t.Run(name, func(t *testing.T) {
			require.NotEqual(t, data, altered)
			target := newProfileTestApp(t)
			import103(t, target, altered, 400)
			require.Zero(t, count103(t, target, `SELECT (SELECT count(*) FROM listens)+(SELECT count(*) FROM artists)`))
		})
	}

	// A member that is not an image is skipped; the history and the other cover still load.
	broken := with(func(f map[string][]byte, m *export.PackageManifest) {
		content := []byte("not an image")
		sum := sha256.Sum256(content)
		name := "images/" + hex.EncodeToString(sum[:]) + ".webp"
		delete(f, m.Images[0].File)
		f[name] = content
		m.Images[0].PackageFile = export.PackageFile{File: name, Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}
	})
	target := newProfileTestApp(t)
	import103(t, target, broken, 204)
	require.Positive(t, count103(t, target, `SELECT count(*) FROM listens`))
	ids := imageIDs103(t, target)
	require.False(t, exists103(ids[0]))
	require.True(t, exists103(ids[1]))
	t.Cleanup(func() { _ = imagecache.DeleteImage(uuid.MustParse(ids[1])) })
}

// TestPackageImageLimit103 leaves out covers past the budget, so the package stays loadable.
func TestPackageImageLimit103(t *testing.T) {
	previous := export.MaxPackageImages
	export.MaxPackageImages = 1
	t.Cleanup(func() { export.MaxPackageImages = previous })
	data, _ := package103(t)
	_, manifest := members103(t, data)
	require.Len(t, manifest.Images, 1)
	import103(t, newProfileTestApp(t), data, 204)
}

// TestPackageFolderImport103 loads a package placed in the import folder, where the store is not
// wrapped by the upload counter and the file name selects the format.
func TestPackageFolderImport103(t *testing.T) {
	data, covers := package103(t)
	for _, id := range covers {
		require.NoError(t, imagecache.DeleteImage(id))
	}
	target := newProfileTestApp(t)
	folder := filepath.Join(cfg.ConfigDir(), "import", "1")
	require.NoError(t, os.MkdirAll(folder, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "tunetrail_export.zip"), data, 0600))
	w := target.request("POST", archivePath103+"import", `{"filename":"tunetrail_export.zip"}`, "", true)
	require.Equal(t, 204, w.Code, w.Body.String())
	for _, id := range imageIDs103(t, target) {
		require.True(t, exists103(id), "cover missing")
		t.Cleanup(func() { _ = imagecache.DeleteImage(uuid.MustParse(id)) })
	}

	refused := target.request("GET", archivePath103+"export?images=1&version=2", "", "", true)
	require.Empty(t, refused.Header().Get("Content-Disposition"))
}
