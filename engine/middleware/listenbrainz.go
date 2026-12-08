package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/ebrgr/TuneTrail/internal/admin"
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/logger"
	"github.com/ebrgr/TuneTrail/internal/models"
	"github.com/ebrgr/TuneTrail/internal/utils"
	"github.com/go-chi/chi/v5"
)

// ResolveAPIKey resolves the full live player credential without granting session authority.
// It never creates a session actor or combines a cookie with token permissions.
func ResolveAPIKey(r *http.Request, store db.ProfileStore) (*models.ListeningProfile, error) {
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 {
		return nil, db.ErrNotFound
	}
	fields := strings.Fields(headers[0])
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Token") || len(fields[1]) > 1024 {
		return nil, db.ErrNotFound
	}
	p, err := store.GetProfileByAPIKey(r.Context(), fields[1])
	if err != nil {
		return nil, err
	}
	return p, nil
}

// ListenBrainzRequests records only the path, never headers, query strings or credentials.
func ListenBrainzRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		logger.FromContext(r.Context()).Debug().Str("path", r.URL.Path).Msg("ListenBrainz request")
		next.ServeHTTP(w, r)
	})
}

// ListenBrainzStats keeps public anonymity separate from explicit machine authorization.
// Every denied target is hidden alike, including missing profiles and insufficient credentials.
func ListenBrainzStats(store db.ProfileStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Add("Vary", "Authorization")
			p, err := store.GetListeningProfile(r.Context(), chi.URLParam(r, "user"))
			if err != nil {
				if !errors.Is(err, db.ErrNotFound) {
					utils.WriteError(w, "failed to resolve profile", 500)
				} else {
					listeningNotFound(w)
				}
				return
			}
			if _, present := r.Header["Authorization"]; present {
				principal, err := ResolveAPIKey(r, store)
				if err != nil && !errors.Is(err, db.ErrNotFound) {
					utils.WriteError(w, "failed to validate API key", 500)
					return
				}
				if err != nil || principal.ID != p.ID {
					listeningNotFound(w)
					return
				}
			} else if admin.AuthorizeAction(nil, admin.ReadListening, p) != nil {
				// Anonymous reads follow the same policy as the web pages, so the two cannot drift apart.
				listeningNotFound(w)
				return
			}
			next.ServeHTTP(w, r.WithContext(withProfile(r.Context(), p)))
		})
	}
}
