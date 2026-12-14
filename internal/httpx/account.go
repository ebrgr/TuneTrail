package httpx

// AccountDestination is the shared authenticated account document.
const AccountDestination = "/account"

// LoginDestination is the neutral sign-in document.
const LoginDestination = "/login"

// IsAccountPath recognizes the account document and its legacy and current tabs.
func IsAccountPath(p string) bool {
	switch p {
	case AccountDestination, AccountDestination + "/profile", AccountDestination + "/keys",
		AccountDestination + "/history", AccountDestination + "/relay", AccountDestination + "/reconciliation", AccountDestination + "/rules", AccountDestination + "/home":
		return true
	}
	return false
}
