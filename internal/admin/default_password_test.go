package admin

import "testing"

// TestDefaultPasswordMarker275 keeps the warning to the marked account until it changes its password.
func TestDefaultPasswordMarker275(t *testing.T) {
	MarkDefaultPassword(3)
	t.Cleanup(func() { defaultPasswordUser.Store(0) })
	if !DefaultPasswordInUse(3) || DefaultPasswordInUse(4) || DefaultPasswordInUse(0) {
		t.Fatal("marker must match only account 3")
	}
	clearDefaultPassword(4)
	if !DefaultPasswordInUse(3) {
		t.Fatal("another account must not clear the marker")
	}
	clearDefaultPassword(3)
	if DefaultPasswordInUse(3) {
		t.Fatal("a new password must clear the marker")
	}
}
