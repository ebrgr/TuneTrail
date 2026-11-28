// Package passwords is the single place that hashes account passwords.
package passwords

import (
	"fmt"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// cost is the bcrypt work factor. Only UseMinimumCostForTests changes it.
var cost = bcrypt.DefaultCost

// dummy is compared when a login has no active account, so that it costs as much as a real one.
var dummy = mustDummy()

// Hash derives the stored form of an account password at the current cost.
func Hash(password []byte) ([]byte, error) {
	return bcrypt.GenerateFromPassword(password, cost)
}

// Dummy returns a hash at the same cost as stored credentials that matches no account.
func Dummy() []byte {
	return dummy
}

// UseMinimumCostForTests makes hashing cheap in test binaries, where bcrypt under the race
// detector dominated the running time. It panics anywhere else, and no configuration reaches it.
// Call it from an init function of a test file, before any password is hashed.
func UseMinimumCostForTests() {
	if !testing.Testing() {
		panic("passwords: the minimum cost is reserved for tests")
	}
	cost = bcrypt.MinCost
	dummy = mustDummy()
}

// mustDummy builds the comparison hash; bcrypt only fails here on an invalid cost.
func mustDummy() []byte {
	hash, err := Hash([]byte("tunetrail-invalid-login"))
	if err != nil {
		panic(fmt.Errorf("initialize login hash: %w", err))
	}
	return hash
}
