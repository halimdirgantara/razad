package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
)

// hashToken is the only at-rest form of a session token. The raw token exists
// in the client and in the request that created it; the database holds the
// digest so a stolen backup cannot be replayed as a live session.
func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// IsOperator reports whether the authenticated caller holds daemon-operator
// authority. Daemon-wide surfaces (backups, jobs, audit wildcards) use it.
func IsOperator(r *http.Request) bool {
	user := GetUser(r)
	return user != nil && user.IsOperator
}
