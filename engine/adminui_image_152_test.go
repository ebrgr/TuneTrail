package engine

import (
	"bytes"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestNoJavascriptImagePage152 keeps the image task page usable without JavaScript:
// it reuses the dialog's column layout classes, its Cancel link returns to the same
// page through the safe return handling, and the drag hint stays out because it
// cannot work without the dialog script.
func TestNoJavascriptImagePage152(t *testing.T) {
	a := taskApp139(t)
	base := "/second/manage/album/11"
	page := taskRequest139(a, "GET", base+"/image", a.cookie, nil, nil)
	require.Equal(t, 200, page.Code, page.Body.String())
	body := page.Body.String()
	// The page shares the dialog form's classes, styled by the same rulesheet.
	require.Contains(t, body, `class="artwork-upload"`)
	require.Contains(t, body, `class="artwork-actions"`)
	require.Contains(t, body, `enctype="multipart/form-data"`)
	require.Contains(t, body, `name="image"`)
	// Cancel is a plain link back to the page's own address, never an unchecked URL.
	require.Contains(t, body, `data-task-cancel`)
	require.Contains(t, body, `href="/second/manage/album/11/image"`)
	// The page has no dialog wrapper and no hint promising a drag that needs JavaScript.
	require.NotContains(t, body, "media-task-dialog")
	require.NotContains(t, body, "drag and drop")

	// The dialog fragment keeps its drag hint, where dropping onto the cover works.
	dialog := taskRequest139(a, "GET", base+"/image?partial=1", a.cookie, nil,
		map[string]string{"X-TuneTrail-Partial": "1", "X-TuneTrail-Dialog": "1"})
	require.Equal(t, 200, dialog.Code, dialog.Body.String())
	require.Contains(t, dialog.Body.String(), "drag and drop")
	require.Contains(t, dialog.Body.String(), `data-task-cancel`)

	// Tracks share the same page contract.
	track := taskRequest139(a, "GET", "/second/manage/track/12/image", a.cookie, nil, nil)
	require.Equal(t, 200, track.Code, track.Body.String())
	require.Contains(t, track.Body.String(), `class="artwork-upload"`)
	require.NotContains(t, track.Body.String(), "drag and drop")

	// The plain multipart submit works without JavaScript and returns to the task page.
	out := artworkPost152(t, a, base+"/image", base+"/artwork")
	require.Equal(t, 303, out.Code, out.Body.String())
	require.Equal(t, base+"/image", out.Header().Get("Location"))
}

// artworkPost152 submits the real upload form the way a no-JavaScript browser does.
func artworkPost152(t *testing.T, a *profileTestApp, pagePath, postPath string) *httptest.ResponseRecorder {
	t.Helper()
	form := taskForm139(t, a, pagePath)
	form.Set("image_url", "")
	var pngBytes bytes.Buffer
	require.NoError(t, png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 16, 16))))
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	// The CSRF field must lead the multipart body (ISSUE-111).
	require.NoError(t, writer.WriteField("csrf_token", form.Get("csrf_token")))
	for key, values := range form {
		if key == "csrf_token" {
			continue
		}
		for _, value := range values {
			require.NoError(t, writer.WriteField(key, value))
		}
	}
	part, err := writer.CreateFormFile("image", "fixture.png")
	require.NoError(t, err)
	_, err = part.Write(pngBytes.Bytes())
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	r := httptest.NewRequest("POST", "http://koito.test"+postPath, bytes.NewReader(body.Bytes()))
	r.Header.Set("Content-Type", writer.FormDataContentType())
	r.AddCookie(&http.Cookie{Name: "tunetrail_session", Value: a.cookie})
	out := httptest.NewRecorder()
	a.router.ServeHTTP(out, r)
	return out
}
