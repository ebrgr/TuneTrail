package handlers

import (
	"errors"
	"net/http"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/logger"
	"github.com/ebrgr/TuneTrail/internal/utils"
)

func FirstActivityHandler(store db.ListenStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		l := logger.FromContext(ctx)

		unix, err := store.GetFirstListenUnix(ctx)
		if err != nil {
			// An empty history is a valid answer, not a server fault: report
			// 200 with a null time, keeping the shape used for real listens.
			if errors.Is(err, db.ErrNotFound) {
				utils.WriteJSON(w, http.StatusOK, struct {
					Time *time.Time `json:"time"`
				}{})
				return
			}
			// Real store failures stay 500, are logged above debug level and
			// never expose details to the client.
			l.Err(err).Msg("Failed to get first listen unix")
			utils.WriteError(w, "failed to get first listen activity", http.StatusInternalServerError)
			return
		}

		t := time.Unix(unix, 0).UTC()
		utils.WriteJSON(w, http.StatusOK, struct {
			Time *time.Time `json:"time"`
		}{
			Time: &t,
		})
	}
}
