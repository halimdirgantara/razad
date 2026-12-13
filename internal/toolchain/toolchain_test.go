package toolchain

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func TestEnsureNodeDownloadsAndVerifies(t *testing.T) {
	version := "v9.9.9"
	archive := tarGz(t, map[string]string{
		"node-" + version + "/bin/node": "#!/bin/sh\necho " + version + "\n",
		"node-" + version + "/bin/npm":  "#!/bin/sh\necho npm\n",
	})
	sum := sha256.Sum256(archive)
	name := "node-" + version + "-linux-x64.tar.gz"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + version + "/SHASUMS256.txt":
			fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), name)
		case "/" + version + "/" + name:
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	m := New(t.TempDir())
	m.NodeVersion = version
	m.NodeDistBase = srv.URL
	bin, err := m.EnsureNode(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(bin, "node")); err != nil {
		t.Fatalf("node missing: %v", err)
	}
	// Second call is a cache hit and must not download again.
	if bin2, err := m.EnsureNode(context.Background()); err != nil || bin2 != bin {
		t.Fatalf("cache hit: %q %v", bin2, err)
	}
}

func TestEnsureNodeRejectsBadChecksum(t *testing.T) {
	version := "v9.9.9"
	archive := tarGz(t, map[string]string{"node-" + version + "/bin/node": "x"})
	name := "node-" + version + "-linux-x64.tar.gz"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + version + "/SHASUMS256.txt":
			fmt.Fprintf(w, "%s  %s\n", "0000", name)
		case "/" + version + "/" + name:
			w.Write(archive)
		}
	}))
	defer srv.Close()
	m := New(t.TempDir())
	m.NodeVersion = version
	m.NodeDistBase = srv.URL
	if _, err := m.EnsureNode(context.Background()); err == nil {
		t.Fatal("bad checksum accepted")
	}
}

func TestEnsureComposerVerifies(t *testing.T) {
	body := []byte("<?php // composer")
	sum := sha256.Sum256(body)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/composer.phar":
			w.Write(body)
		case "/composer.phar.sha256sum":
			fmt.Fprintf(w, "%s  composer.phar\n", hex.EncodeToString(sum[:]))
		}
	}))
	defer srv.Close()
	m := New(t.TempDir())
	m.ComposerURL = srv.URL + "/composer.phar"
	m.ComposerSumURL = srv.URL + "/composer.phar.sha256sum"
	path, err := m.EnsureComposer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(body) {
		t.Fatalf("composer content: %q %v", got, err)
	}
}
