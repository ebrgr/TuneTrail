package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDashboardStatsStoreFailure preserves status and prevents credential fallback on storage failure.
func TestDashboardStatsStoreFailure(t *testing.T) {
	r := httptest.NewRequest("GET", "/apis/tunetrail/v1/stats", nil)
	r.Header.Set("Authorization", "Token fictional-key")
	w := httptest.NewRecorder()
	DashboardStatsRead(unavailablePlayerHistoryStore{})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("handler reached") })).ServeHTTP(w, r)
	require.Equal(t, 500, w.Code)
	require.JSONEq(t, `{"code":500,"error":"failed to validate API key"}`, w.Body.String())
}
