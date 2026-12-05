package security

type PasswordHasher interface {
	Hash(password string) (string, error)
	Compare(hash, password string) error
	// NeedsRehash reports whether a stored hash is weaker than what Hash produces today.
	NeedsRehash(hash string) bool
}
