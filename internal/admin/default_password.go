package admin

import "sync/atomic"

// defaultPasswordUser holds the ID of the account still using the configured default password
// (ISSUE-275), or 0. It is set once at startup and cleared when that account changes its password,
// so pages show the warning without hashing on every request.
var defaultPasswordUser atomic.Int64

// MarkDefaultPassword records that account id still signs in with the default password (ISSUE-275).
func MarkDefaultPassword(id int32) { defaultPasswordUser.Store(int64(id)) }

// DefaultPasswordInUse reports whether account id was found with the default password and has not
// changed it since (ISSUE-275). It only informs a warning; it never blocks an action.
func DefaultPasswordInUse(id int32) bool {
	return id != 0 && defaultPasswordUser.Load() == int64(id)
}

// clearDefaultPassword drops the warning once account id saves a new password (ISSUE-275).
func clearDefaultPassword(id int32) { defaultPasswordUser.CompareAndSwap(int64(id), 0) }

// ValidPassword applies the account password limits to a configured value (ISSUE-275); it reuses
// validAccountPassword so the bootstrap and the Account page cannot drift apart.
func ValidPassword(password string) bool { return validAccountPassword(password) }
