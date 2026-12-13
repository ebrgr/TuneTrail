package httpx

import "net/http"

// SecureRequest preserves the existing TLS/proxy deployment contract.
func SecureRequest(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}
