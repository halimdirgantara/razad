package database

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedisEngineCommandUsesPrivateConfigWithAuth(t *testing.T) {
	dir := t.TempDir()
	svc := &Service{}
	cmd, err := svc.engineCommand(&Instance{Engine: "redis", Host: "127.0.0.1", Port: 33001, Password: "s3cret"}, dir)
	if err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(dir, "redis.conf")
	info, err := os.Stat(conf)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %o", info.Mode().Perm())
	}
	raw, _ := os.ReadFile(conf)
	body := string(raw)
	for _, want := range []string{"requirepass s3cret", `rename-command CONFIG ""`, `rename-command MODULE ""`, "bind 127.0.0.1"} {
		if !strings.Contains(body, want) {
			t.Fatalf("config missing %q:\n%s", want, body)
		}
	}
	if !strings.Contains(cmd, conf) {
		t.Fatalf("command does not use config: %q", cmd)
	}
}
