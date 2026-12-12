package listenbrainz

import (
	"encoding/json"
	"net/http"
)

// WriteError encodes the upstream API envelope without interpolating untrusted strings.
func WriteError(w http.ResponseWriter, message string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	// A failed response write means the client has disconnected; no retry is possible.
	_ = json.NewEncoder(w).Encode(struct {
		Code  int    `json:"code"`
		Error string `json:"error"`
	}{code, message})
}
