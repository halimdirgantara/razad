package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v0.13.2", "v0.13.2", 0},
		{"v0.14.0", "v0.13.9", 1},
		{"v0.13.10", "v0.13.9", 1},
		{"0.9.0", "v0.10.0", -1},
		{"v1.0.0-rc1", "v1.0.0", -1},
		{"garbage", "v1.0.0", 0},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestCheckerAndCache(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		fmt.Fprint(w, `{"tag_name":"v9.9.9","html_url":"https://example.test/v9.9.9","body":"notes"}`)
	}))
	defer srv.Close()
	c := NewChecker("owner/repo")
	c.APIBase = srv.URL
	rel, available, err := c.Check(t.Context(), "v9.9.8")
	if err != nil || !available || rel.Version != "v9.9.9" {
		t.Fatalf("check: %+v %v %v", rel, available, err)
	}
	if _, _, err := c.Check(t.Context(), "v9.9.8"); err != nil {
		t.Fatal(err)
	}
	if hits != 1 {
		t.Fatalf("cache should avoid a second call, got %d hits", hits)
	}
}

func TestInstallReplacesBinaryAfterChecksum(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "razad-daemon")
	if err := os.WriteFile(dest, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	archive := releaseArchive(t, "v9.9.9")
	asset := fmt.Sprintf("razad-daemon_9.9.9_linux_%s.tar.gz", runtime.GOARCH)
	sum := sha256.Sum256(archive)
	sums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), asset)

	mux := http.NewServeMux()
	mux.HandleFunc("/"+asset, func(w http.ResponseWriter, r *http.Request) { w.Write(archive) })
	mux.HandleFunc("/SHA256SUMS", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, sums) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ver, err := installFrom(t.Context(), srv.Client(), srv.URL, "v9.9.9", dest)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if ver != "9.9.9" {
		t.Fatalf("version %q", ver)
	}
	raw, _ := os.ReadFile(dest)
	if !strings.Contains(string(raw), "v9.9.9") {
		t.Fatalf("binary not replaced: %q", string(raw))
	}
	if _, err := os.Stat(dest + ".prev"); err != nil {
		t.Fatalf("previous binary not kept: %v", err)
	}
}

func TestInstallRejectsBadChecksum(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "razad-daemon")
	os.WriteFile(dest, []byte("old"), 0o755)
	archive := releaseArchive(t, "v9.9.9")
	asset := fmt.Sprintf("razad-daemon_9.9.9_linux_%s.tar.gz", runtime.GOARCH)
	mux := http.NewServeMux()
	mux.HandleFunc("/"+asset, func(w http.ResponseWriter, r *http.Request) { w.Write(archive) })
	mux.HandleFunc("/SHA256SUMS", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n", strings.Repeat("0", 64), asset)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if _, err := installFrom(t.Context(), srv.Client(), srv.URL, "v9.9.9", dest); err == nil {
		t.Fatal("a bad checksum must abort")
	}
	raw, _ := os.ReadFile(dest)
	if string(raw) != "old" {
		t.Fatal("destination must stay untouched")
	}
}

func releaseArchive(t *testing.T, version string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	script := "#!/bin/sh\necho razad-daemon " + version + "\n"
	if err := tw.WriteHeader(&tar.Header{Name: "razad-daemon", Mode: 0o755, Size: int64(len(script)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(script)); err != nil {
		t.Fatal(err)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}
