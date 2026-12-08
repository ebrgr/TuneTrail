package webassets

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// TestNewsHTTP proves version/language cache separation, conditional reads, and safe rejection.
func TestNewsHTTP(t *testing.T) {
	calls := 0
	load := sync.OnceValue(func() newsResponse {
		calls++
		news := releaseNews("\n## [0.0.144]\n\n- <script>alert(1)</script>\n", "0.0.144")
		data, err := json.Marshal(news)
		if err != nil {
			t.Fatal(err)
		}
		return newsResponse{current: news.Current, data: data}
	})
	handler := newsHandler(load)
	get := func(method, path, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Cookie", "tunetrail_session=not-a-session; tunetrail_language=pt-BR")
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	en := get("GET", "/release-notes.json?v=0.0.144&lang=en", "")
	if en.Code != 200 || !strings.Contains(en.Header().Get("Cache-Control"), "immutable") || en.Header().Get("Content-Language") != "en" || en.Header().Get("Set-Cookie") != "" || strings.Contains(en.Body.String(), "<script>") {
		t.Fatalf("GET: %d %s %s", en.Code, en.Header(), en.Body.String())
	}
	// JSON preserves the original section and never exposes the retired block representation.
	var decoded News
	if err := json.Unmarshal(en.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Entries[0].Text != "## [0.0.144]\n\n- <script>alert(1)</script>\n" || strings.Contains(en.Body.String(), `"Blocks"`) {
		t.Fatal("original source text was rewritten")
	}
	pt := get("GET", "/release-notes.json?v=0.0.144&lang=pt-BR", "")
	if pt.Header().Get("ETag") == en.Header().Get("ETag") || pt.Header().Get("Content-Language") != "pt-BR" || pt.Body.String() != en.Body.String() {
		t.Fatal("language URL mixed cache variants")
	}
	conditional := get("GET", "/release-notes.json?v=0.0.144&lang=en", en.Header().Get("ETag"))
	if conditional.Code != http.StatusNotModified || conditional.Body.Len() != 0 {
		t.Fatal("conditional GET")
	}
	head := get("HEAD", "/release-notes.json?v=0.0.144&lang=en", "")
	if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("ETag") != en.Header().Get("ETag") {
		t.Fatal("HEAD")
	}
	if calls != 1 {
		t.Fatalf("parsed %d times", calls)
	}
	for _, path := range []string{"/release-notes.json", "/release-notes.json?v=0.0.143&lang=en", "/release-notes.json?v=0.0.144&lang=es", "/release-notes.json?v=0.0.144&lang=en&profile=secret", "/release-notes.json?v=0.0.144&v=other&lang=en"} {
		w := get("GET", path, "")
		if w.Code != 404 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
			t.Fatalf("bad request %s: %d", path, w.Code)
		}
	}
	post := get("POST", "/release-notes.json?v=0.0.144&lang=en", "")
	if post.Code != 405 || post.Header().Get("Allow") != "GET, HEAD" {
		t.Fatal("mutation accepted")
	}
}
