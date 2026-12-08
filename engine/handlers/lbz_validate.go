package handlers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/ebrgr/TuneTrail/engine/middleware"
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/utils"
)

type LbzValidateResponse struct {
	Code     int    `json:"code"`
	Message  string `json:"message"`
	Valid    bool   `json:"valid"`
	UserName string `json:"user_name,omitempty"`
}

// LbzValidateTokenHandler follows ListenBrainz's 200/valid:false contract for any live player key.
// Tokens are accepted only in Authorization to avoid exposing credentials in URLs and logs.
func LbzValidateTokenHandler(store db.ProfileStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		headers := r.Header.Values("Authorization")
		fields := strings.Fields(r.Header.Get("Authorization"))
		if len(headers) != 1 || len(fields) != 2 || !strings.EqualFold(fields[0], "Token") {
			utils.WriteError(w, "Authorization token required", 400)
			return
		}
		p, err := middleware.ResolveAPIKey(r, store)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			utils.WriteError(w, "failed to validate API key", 500)
			return
		}
		response := LbzValidateResponse{Code: 200, Message: "Token invalid."}
		if err == nil {
			response.Valid = true
			response.Message = "Token valid."
			response.UserName = p.Slug
		}
		utils.WriteJSON(w, 200, response)
	}
}
