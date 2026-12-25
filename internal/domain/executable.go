package domain

import (
	"crypto/sha256"
	"encoding/hex"
)

// ExecutableID links process samples to foreground sessions without adding
// raw paths or transient PIDs to resource history.
func ExecutableID(path string) string {
	digest := sha256.Sum256([]byte(path))
	return "exe:" + hex.EncodeToString(digest[:16])
}
