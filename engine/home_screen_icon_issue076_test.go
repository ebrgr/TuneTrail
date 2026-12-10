package engine

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestHomeScreenIcons076 covers what a phone reads when saving "/" or "/<user>" to the home screen.
func TestHomeScreenIcons076(t *testing.T) {
	app := newProfileTestApp(t)
	get := func(path string) []byte {
		t.Helper()
		response := app.request(http.MethodGet, path, "", "", false)
		require.Equal(t, http.StatusOK, response.Code, path)
		return response.Body.Bytes()
	}
	// An opaque icon has no transparent corner for the launcher to paint.
	opaque := func(path string, size int) {
		t.Helper()
		img, err := png.Decode(bytes.NewReader(get(path)))
		require.NoError(t, err, path)
		require.Equal(t, size, img.Bounds().Dx(), path)
		require.Equal(t, size, img.Bounds().Dy(), path)
		for y := range size {
			for x := range size {
				_, _, _, alpha := img.At(x, y).RGBA()
				require.EqualValues(t, 0xffff, alpha, "%s at %d,%d", path, x, y)
			}
		}
	}

	links := regexp.MustCompile(`<link rel="(apple-touch-icon|manifest)"[^>]* href="([^"]+)"`)
	for _, page := range []string{"/", "/default", "/admin"} {
		found := map[string]string{}
		for _, match := range links.FindAllStringSubmatch(string(get(page)), -1) {
			found[match[1]] = match[2]
		}
		require.Len(t, found, 2, page)
		get(found["manifest"])
		opaque(found["apple-touch-icon"], 180)
	}

	opaque("/apple-touch-icon.png", 180)
	icon := app.request(http.MethodGet, "/favicon.ico", "", "", false)
	require.Equal(t, http.StatusOK, icon.Code)
	require.Equal(t, "image/x-icon", icon.Header().Get("Content-Type"))

	var manifest map[string]any
	require.NoError(t, json.Unmarshal(get("/public/site.webmanifest"), &manifest))
	require.NotContains(t, manifest, "start_url", "a fixed start URL would replace the saved profile address")
	require.Equal(t, "/", manifest["scope"])
	require.Equal(t, "browser", manifest["display"])
	var maskable int
	for _, raw := range manifest["icons"].([]any) {
		entry := raw.(map[string]any)
		get(entry["src"].(string))
		if entry["purpose"] == "maskable" {
			maskable++
			opaque(entry["src"].(string), 512)
		}
	}
	require.Equal(t, 1, maskable)
}
