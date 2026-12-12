package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/models"
	"github.com/stretchr/testify/require"
)

type unavailablePlayerHistoryStore struct{ db.DB }

// GetProfileByAPIKey simulates a store failure; any fallback would panic on the embedded nil DB.
func (unavailablePlayerHistoryStore) GetProfileByAPIKey(context.Context, string) (*models.ListeningProfile, error) {
	return nil, errors.New("private database failure")
}

// TestPlayerHistoryStoreFailure keeps infrastructure failures distinct and never falls back.
func TestPlayerHistoryStoreFailure(t *testing.T) {
	r := httptest.NewRequest("GET", "/apis/tunetrail/v1/stats", nil)
	r.Header.Set("Authorization", "Token fictional-key")
	r.AddCookie(&http.Cookie{Name: "tunetrail_session", Value: "fictional-session"})
	w := httptest.NewRecorder()
	PlayerHistoryRead(unavailablePlayerHistoryStore{})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("handler reached") })).ServeHTTP(w, r)
	require.Equal(t, 500, w.Code)
	require.NotContains(t, w.Body.String(), "private database failure")
	require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
}
