package adminui

import "github.com/ebrgr/TuneTrail/internal/passwords"

// Accounts created by this test binary use the cheapest hash; see the passwords package.
func init() { passwords.UseMinimumCostForTests() }
