package policy

import "net/netip"

// Permission separates cleartext from access to a specific reserved network.
type Permission struct {
	HostPort      string
	Prefix        netip.Prefix
	HTTP, Private bool
}

// Permissions is an immutable, profile-scoped snapshot for a single claim.
type Permissions []Permission

// NetworkPolicy combines the instance configuration snapshot with the exceptions saved by earlier versions.
type NetworkPolicy struct {
	Permissions             Permissions
	AllowHTTP, AllowPrivate bool
}

// Allows checks exceptions without granting instance-wide permissions.
func (permissions Permissions) Allows(scheme, hostPort string, ip netip.Addr) bool {
	return (NetworkPolicy{Permissions: permissions}).Allows(scheme, hostPort, ip)
}

// Allows requires both permissions when cleartext reaches a reserved address. The global private
// permission also covers loopback and link-local (ISSUE-268); forbidden addresses never pass.
func (policy NetworkPolicy) Allows(scheme, hostPort string, ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if IsForbiddenAddress(ip) {
		return false
	}
	cleartext, reserved := scheme != "http" || policy.AllowHTTP, !IsReservedAddress(ip) || policy.AllowPrivate
	for _, p := range policy.Permissions {
		if p.HostPort != hostPort {
			continue
		}
		if p.HTTP && (!p.Prefix.IsValid() || p.Prefix.Contains(ip)) {
			cleartext = true
		}
		if p.Private && p.Prefix.Contains(ip) {
			reserved = true
		}
	}
	return cleartext && reserved
}

// Status is the saved relay state shown on its profile, without the credential (ISSUE-268).
type Status struct {
	Configured, Enabled bool
	// Paused reports an enabled relay that is not sending; Diagnostic holds its reason.
	Paused     bool
	Diagnostic Diagnostic
}
