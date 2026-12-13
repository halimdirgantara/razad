// Package toolchain downloads per-data-directory build tools so a deploy does
// not depend on what the host happens to have installed. Only tools that can
// run without root are provisioned: Node.js (with npm) and Composer.
package toolchain

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// NodeVersion is the LTS line Razad installs in its data directory.
const NodeVersion = "v20.19.0"

// Manager owns <data>/toolchains.
type Manager struct {
	Root           string
	Client         *http.Client
	NodeVersion    string
	NodeDistBase   string
	ComposerURL    string
	ComposerSumURL string
}

// New returns a manager rooted at dir (typically <data>/toolchains).
func New(dir string) *Manager {
	return &Manager{
		Root:           dir,
		Client:         &http.Client{Timeout: 5 * time.Minute},
		NodeVersion:    NodeVersion,
		NodeDistBase:   "https://nodejs.org/dist",
		ComposerURL:    "https://getcomposer.org/download/latest-stable/composer.phar",
		ComposerSumURL: "https://getcomposer.org/download/latest-stable/composer.phar.sha256sum",
	}
}

// NodeBinDir returns the bin directory of the provisioned Node.js, or "".
func (m *Manager) NodeBinDir() string {
	dir := filepath.Join(m.Root, "node-"+m.NodeVersion)
	if _, err := os.Stat(filepath.Join(dir, "bin", "node")); err != nil {
		return ""
	}
	return filepath.Join(dir, "bin")
}

// EnsureNode downloads and unpacks Node.js when it is not already present.
func (m *Manager) EnsureNode(ctx context.Context) (string, error) {
	if dir := m.NodeBinDir(); dir != "" {
		return dir, nil
	}
	if err := os.MkdirAll(m.Root, 0o755); err != nil {
		return "", err
	}
	arch := "x64"
	if runtime.GOARCH == "arm64" {
		arch = "arm64"
	}
	name := fmt.Sprintf("node-%s-linux-%s.tar.gz", m.NodeVersion, arch)
	base := strings.TrimRight(m.NodeDistBase, "/") + "/" + m.NodeVersion
	sumURL := base + "/SHASUMS256.txt"

	want, err := m.checksumFrom(ctx, sumURL, name)
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(m.Root, "node-*.tar.gz")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpName)

	if err := m.download(ctx, base+"/"+name, tmpName, want); err != nil {
		return "", err
	}
	dest := filepath.Join(m.Root, "node-"+m.NodeVersion)
	if err := os.RemoveAll(dest); err != nil {
		return "", err
	}
	if err := extractTarGz(tmpName, dest, "node-"+m.NodeVersion); err != nil {
		return "", fmt.Errorf("extract node: %w", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "bin", "node")); err != nil {
		return "", fmt.Errorf("node archive did not contain bin/node")
	}
	return filepath.Join(dest, "bin"), nil
}

// EnsureComposer downloads composer.phar and verifies its published checksum.
func (m *Manager) EnsureComposer(ctx context.Context) (string, error) {
	path := filepath.Join(m.Root, "composer.phar")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if err := os.MkdirAll(m.Root, 0o755); err != nil {
		return "", err
	}
	want, err := m.checksumFrom(ctx, m.ComposerSumURL, "composer.phar")
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(m.Root, "composer-*.phar")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpName)
	if err := m.download(ctx, m.ComposerURL, tmpName, want); err != nil {
		return "", err
	}
	if err := os.Chmod(tmpName, 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return "", err
	}
	return path, nil
}

func (m *Manager) checksumFrom(ctx context.Context, url, name string) (string, error) {
	body, err := m.get(ctx, url)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && (fields[1] == name || strings.HasSuffix(fields[1], "/"+name)) {
			return fields[0], nil
		}
	}
	// composer.phar.sha256sum may contain only the digest.
	if f := strings.Fields(string(body)); len(f) == 1 && len(f[0]) == 64 {
		return f[0], nil
	}
	return "", fmt.Errorf("no checksum for %s at %s", name, url)
}

func (m *Manager) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := m.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

func (m *Manager) download(ctx context.Context, url, dest, want string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := m.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 200<<20))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("checksum mismatch for %s", filepath.Base(dest))
	}
	return nil
}

// extractTarGz unpacks src into dest, dropping the archive's top directory
// (expected to equal strip) and refusing paths that escape dest.
func extractTarGz(src, dest, strip string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(hdr.Name)
		parts := strings.SplitN(name, string(os.PathSeparator), 2)
		if len(parts) < 2 || parts[0] != strip {
			continue
		}
		rel := parts[1]
		if rel == "" || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return fmt.Errorf("unsafe archive path %q", hdr.Name)
		}
		target := filepath.Join(dest, rel)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode)&0o777)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, io.LimitReader(tr, 200<<20)); err != nil {
				out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			// Node's bin/npm is a symlink into lib/node_modules.
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		}
	}
	return nil
}
