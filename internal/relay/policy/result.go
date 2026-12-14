package policy

import "time"

// Class identifies an attempt outcome without exposing the request or response.
type Class string

const (
	Success       Class = "success"
	BadRequest    Class = "bad_request"
	Auth          Class = "auth"
	Redirect      Class = "redirect"
	Route         Class = "route"
	RateLimited   Class = "rate_limited"
	Server        Class = "server"
	Transient     Class = "transient"
	TLS           Class = "tls"
	PolicyBlocked Class = "policy_blocked"
	ConfigInvalid Class = "config_invalid"
)

// Result contains only sanitized data for the delivery scheduler.
type Result struct {
	Status        int
	Class         Class
	ServerWait    time.Duration
	RemainingZero bool
	Diagnostic    Diagnostic
}
