package pin

import (
	"crypto/rand"
	"fmt"
	"math/big"
)

// New returns a random 4-digit PIN (1000-9999).
func New() string {
	for {
		n, err := rand.Int(rand.Reader, big.NewInt(9000))
		if err == nil {
			return fmt.Sprintf("%d", n.Int64()+1000)
		}
	}
}

// UniqueInBatch returns a PIN not yet in used, and marks it used. For giving out
// several PINs in one go without asking the database.
func UniqueInBatch(used map[string]bool) string {
	for {
		if p := New(); !used[p] {
			used[p] = true
			return p
		}
	}
}
