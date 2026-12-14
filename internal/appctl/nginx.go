package appctl

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// ApplyProxy validates a rendered server block with nginx -t, promotes it, and
// reloads nginx. The daemon sends only the stem and config text; every path is
// derived from the root-owned nginx directory.
func (b *Backend) ApplyProxy(stem, config string) error {
	if !stemPattern.MatchString(stem) {
		return fmt.Errorf("appctl: invalid proxy stem")
	}
	if b.NginxDir == "" {
		b.NginxDir = "/etc/nginx"
	}
	candidate := filepath.Join(b.NginxDir, "sites-available", stem+".conf")
	enabled := filepath.Join(b.NginxDir, "sites-enabled", stem+".conf")
	backup := filepath.Join(b.NginxDir, "backups", stem+".conf.bak")
	if err := os.MkdirAll(filepath.Dir(candidate), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(enabled), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(backup), 0o755); err != nil {
		return err
	}
	if err := writeAtomic(candidate, []byte(config), 0o644); err != nil {
		return err
	}
	if err := b.nginxTest(candidate); err != nil {
		return fmt.Errorf("appctl: nginx test: %w", err)
	}
	hadEnabled := false
	if _, err := os.Stat(enabled); err == nil {
		if err := copyNginxFile(enabled, backup); err != nil {
			return err
		}
		hadEnabled = true
	}
	if err := copyNginxFile(candidate, enabled); err != nil {
		return err
	}
	if err := b.nginxReload(); err != nil {
		if hadEnabled {
			_ = copyNginxFile(backup, enabled)
		} else {
			_ = os.Remove(enabled)
		}
		_ = b.nginxReload()
		return fmt.Errorf("appctl: nginx reload: %w", err)
	}
	return nil
}

// RollbackProxy restores the last known-good enabled config.
func (b *Backend) RollbackProxy(stem string) error {
	if !stemPattern.MatchString(stem) {
		return fmt.Errorf("appctl: invalid proxy stem")
	}
	if b.NginxDir == "" {
		b.NginxDir = "/etc/nginx"
	}
	enabled := filepath.Join(b.NginxDir, "sites-enabled", stem+".conf")
	backup := filepath.Join(b.NginxDir, "backups", stem+".conf.bak")
	if _, err := os.Stat(backup); err != nil {
		return err
	}
	current, _ := os.ReadFile(enabled)
	if err := copyNginxFile(backup, enabled); err != nil {
		return err
	}
	if err := b.nginxTest(enabled); err != nil {
		if current != nil {
			_ = writeAtomic(enabled, current, 0o644)
		}
		return fmt.Errorf("appctl: nginx test: %w", err)
	}
	if err := b.nginxReload(); err != nil {
		if current != nil {
			_ = writeAtomic(enabled, current, 0o644)
			_ = b.nginxReload()
		}
		return fmt.Errorf("appctl: nginx reload: %w", err)
	}
	return nil
}

func (b *Backend) nginxTest(site string) error {
	dir, err := os.MkdirTemp("", "razad-nginx-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	wrapper := filepath.Join(dir, "nginx.conf")
	content := fmt.Sprintf("events {}\nhttp {\n    include %s;\n}\n", site)
	if err := os.WriteFile(wrapper, []byte(content), 0o600); err != nil {
		return err
	}
	_, err = b.run(context.Background(), "", nil, nil, "nginx", "-t", "-p", dir, "-c", wrapper)
	return err
}

func (b *Backend) nginxReload() error {
	_, err := b.run(context.Background(), "", nil, nil, "nginx", "-s", "reload")
	return err
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func copyNginxFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeAtomic(dst, data, 0o644)
}
