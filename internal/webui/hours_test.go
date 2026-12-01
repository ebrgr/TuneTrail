package webui

import (
	"strings"
	"testing"
)

// TestListeningClockShowsValues checks the SVG, table and busiest hour on the home page.
func TestListeningClockShowsValues(t *testing.T) {
	store := pageStore(t)
	h, err := NewHandler(store, Options{})
	if err != nil {
		t.Fatal(err)
	}
	response := pageRequest(h, "/alpha?period=all_time&tz=UTC")
	body := response.Body.String()
	if response.Code != 200 || strings.Count(body, "<line x1=") != 24 || !strings.Contains(body, "Hourly values") || !strings.Contains(body, "Busiest hour") {
		t.Fatalf("missing listening clock: status %d", response.Code)
	}
}
