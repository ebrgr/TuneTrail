package engine

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The probe passes only on a 200 from the configured port (ISSUE-320).
func TestHealthCheck(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/apis/tunetrail/v1/health" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(status)
	}))
	defer server.Close()
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	getenv := func(k string) string { return map[string]string{"TUNETRAIL_LISTEN_PORT": port}[k] }

	if err := HealthCheck(getenv); err != nil {
		t.Fatalf("ready server: %v", err)
	}
	status = http.StatusServiceUnavailable
	if err := HealthCheck(getenv); err == nil {
		t.Fatal("server that is not ready must fail")
	}
	server.Close()
	if err := HealthCheck(getenv); err == nil {
		t.Fatal("closed port must fail")
	}
}
