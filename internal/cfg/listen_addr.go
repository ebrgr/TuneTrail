package cfg

import (
	"net"
	"strconv"
	"strings"
)

// parseListenPort keeps the server's fallback: any non-number means the default port.
func parseListenPort(value string) int {
	port, err := strconv.Atoi(value)
	if err != nil {
		return defaultListenPort
	}
	return port
}

// unbracketHost accepts an already bracketed IPv6 literal, because
// net.JoinHostPort adds the brackets itself (Koito #74).
func unbracketHost(host string) string {
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		return host[1 : len(host)-1]
	}
	return host
}

// ProbeAddr returns the address the container healthcheck must dial (ISSUE-320).
// It reads only the bind address and port, which come from the environment
// (TUNETRAIL_*, KOITO_* and their _FILE forms) and never from conf.toml, so the
// probe does not load the rest of the configuration or touch the data directory.
// A wildcard bind is dialed through IPv4 loopback.
func ProbeAddr(getenv func(string) string) (string, error) {
	bind, _, err := resolveEnv(getenv, BIND_ADDR_ENV)
	if err != nil {
		return "", err
	}
	port, _, err := resolveEnv(getenv, LISTEN_PORT_ENV)
	if err != nil {
		return "", err
	}
	host := unbracketHost(bind.value)
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(parseListenPort(port.value))), nil
}
