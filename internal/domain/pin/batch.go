package pin

import (
	"crypto/rand"
	"fmt"
	"math/big"
)

// UniqueInBatch returns a 4-digit PIN (1000-9999) not yet in used, and marks it
// used. For giving out several PINs in one go without asking the database.
func UniqueInBatch(used map[string]bool) string {
	for {
		n, err := rand.Int(rand.Reader, big.NewInt(9000))
		if err != nil {
			continue
		}
		if p := fmt.Sprintf("%d", n.Int64()+1000); !used[p] {
			used[p] = true
			return p
		}
	}
}
