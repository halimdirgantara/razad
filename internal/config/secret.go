package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// EnsureSecretKey returns the configured secret, or loads/creates a persistent
// one under dataDir/secret.key. The installer writes a commented-out
// secret_key, so a first service start must not depend on the operator having
// filled it in; the file is 0600 and never overwritten once present.
func EnsureSecretKey(dataDir, configured string) (string, error) {
	if strings.TrimSpace(configured) != "" {
		return configured, nil
	}
	path := filepath.Join(dataDir, "secret.key")
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		key := strings.TrimSpace(string(raw))
		if len(key) < 32 {
			return "", fmt.Errorf("config: %s is too short", path)
		}
		return key, nil
	case !errors.Is(err, os.ErrNotExist):
		return "", fmt.Errorf("config: read secret key: %w", err)
	}

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", fmt.Errorf("config: create data dir: %w", err)
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("config: generate secret: %w", err)
	}
	key := hex.EncodeToString(buf)
	// O_EXCL keeps a concurrent start from rotating a key another process
	// just wrote; the loser re-reads the winner's value.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return EnsureSecretKey(dataDir, "")
		}
		return "", fmt.Errorf("config: write secret key: %w", err)
	}
	if _, err := f.WriteString(key + "\n"); err != nil {
		f.Close()
		return "", fmt.Errorf("config: write secret key: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("config: close secret key: %w", err)
	}
	return key, nil
}
