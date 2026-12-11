package middleware

import (
	"net/http"

	"github.com/ebrgr/TuneTrail/internal/db"
)

// PlayerHistoryRead grants a player key history access only on the routes that bind it.
// An explicit credential never falls back to a session or an anonymous profile.
func PlayerHistoryRead(store db.DB) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		player := IngestionKey(store)(next)
		ordinary := ProfileScope(store)(RequireListening(store)(next))
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Add("Vary", "Authorization")
			if _, present := r.Header["Authorization"]; present {
				player.ServeHTTP(w, r)
				return
			}
			ordinary.ServeHTTP(w, r)
		})
	}
}
