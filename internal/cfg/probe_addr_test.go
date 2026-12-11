package cfg

import (
	"os"
	"path/filepath"
	"testing"
)

// The probe must follow every way the server accepts a bind address and port (ISSUE-320).
func TestProbeAddr(t *testing.T) {
	portFile := filepath.Join(t.TempDir(), "port")
	if err := os.WriteFile(portFile, []byte("4999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"default":         {nil, "127.0.0.1:4110"},
		"current name":    {map[string]string{"TUNETRAIL_LISTEN_PORT": "4999"}, "127.0.0.1:4999"},
		"legacy name":     {map[string]string{"KOITO_LISTEN_PORT": "4999"}, "127.0.0.1:4999"},
		"current file":    {map[string]string{"TUNETRAIL_LISTEN_PORT_FILE": portFile}, "127.0.0.1:4999"},
		"legacy file":     {map[string]string{"KOITO_LISTEN_PORT_FILE": portFile}, "127.0.0.1:4999"},
		"invalid port":    {map[string]string{"TUNETRAIL_LISTEN_PORT": "abc"}, "127.0.0.1:4110"},
		"wildcard IPv4":   {map[string]string{"TUNETRAIL_BIND_ADDR": "0.0.0.0"}, "127.0.0.1:4110"},
		"wildcard IPv6":   {map[string]string{"TUNETRAIL_BIND_ADDR": "[::]"}, "127.0.0.1:4110"},
		"specific IPv4":   {map[string]string{"KOITO_BIND_ADDR": "172.17.0.2"}, "172.17.0.2:4110"},
		"bracketed IPv6":  {map[string]string{"TUNETRAIL_BIND_ADDR": "[::1]"}, "[::1]:4110"},
		"hostname + port": {map[string]string{"TUNETRAIL_BIND_ADDR": "localhost", "TUNETRAIL_LISTEN_PORT": "80"}, "localhost:80"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ProbeAddr(func(k string) string { return tc.env[k] })
			if err != nil || got != tc.want {
				t.Fatalf("ProbeAddr() = %q, %v; want %q", got, err, tc.want)
			}
		})
	}

	conflict := map[string]string{"TUNETRAIL_LISTEN_PORT": "1", "KOITO_LISTEN_PORT": "2"}
	if _, err := ProbeAddr(func(k string) string { return conflict[k] }); err == nil {
		t.Fatal("conflicting names must fail, as they do at server startup")
	}
}
