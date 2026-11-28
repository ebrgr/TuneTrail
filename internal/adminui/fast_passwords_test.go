package adminui

import "github.com/ebrgr/TuneTrail/internal/utils"

// Accounts created by this test binary use the cheapest hash; see internal/utils/password.go.
func init() { utils.UseMinimumPasswordCostForTests() }
