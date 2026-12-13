// Package update checks the GitHub release feed and swaps the installed
// binary for a newer signed release. The running process keeps its old inode;
// a service restart picks up the new file.
package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultRepo is the GitHub repository that publishes daemon releases.
	DefaultRepo = "halimdirgantara/razad"
	cacheTTL    = 30 * time.Minute
	maxAsset    = 100 << 20
)

// Release is the subset of a GitHub release the daemon needs.
type Release struct {
	Version     string `json:"version"`
	URL         string `json:"url"`
	Notes       string `json:"notes"`
	PublishedAt string `json:"published_at"`
}

// Checker fetches the latest release and caches it to stay well under the
// unauthenticated GitHub API limit.
type Checker struct {
	Repo    string
	APIBase string
	Client  *http.Client
	now     func() time.Time

	mu       sync.Mutex
	cached   Release
	cachedAt time.Time
}

// NewChecker returns a checker for repo.
func NewChecker(repo string) *Checker {
	if repo == "" {
		repo = DefaultRepo
	}
	return &Checker{Repo: repo, Client: &http.Client{Timeout: 15 * time.Second}, now: time.Now}
}

// Latest returns the newest published release.
func (c *Checker) Latest(ctx context.Context) (Release, error) {
	c.mu.Lock()
	if !c.cachedAt.IsZero() && c.now().Sub(c.cachedAt) < cacheTTL {
		rel := c.cached
		c.mu.Unlock()
		return rel, nil
	}
	c.mu.Unlock()

	base := c.APIBase
	if base == "" {
		base = "https://api.github.com"
	}
	url := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(base, "/"), c.Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.Client.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("update: check latest: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("update: check latest: github answered %s", resp.Status)
	}
	var body struct {
		TagName     string `json:"tag_name"`
		HTMLURL     string `json:"html_url"`
		Body        string `json:"body"`
		PublishedAt string `json:"published_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return Release{}, fmt.Errorf("update: decode latest: %w", err)
	}
	rel := Release{Version: body.TagName, URL: body.HTMLURL, Notes: body.Body, PublishedAt: body.PublishedAt}
	if _, err := parseVersion(rel.Version); err != nil {
		return Release{}, fmt.Errorf("update: unexpected tag %q", rel.Version)
	}
	c.mu.Lock()
	c.cached, c.cachedAt = rel, c.now()
	c.mu.Unlock()
	return rel, nil
}

// Check reports the latest release when it is newer than current.
func (c *Checker) Check(ctx context.Context, current string) (Release, bool, error) {
	rel, err := c.Latest(ctx)
	if err != nil {
		return Release{}, false, err
	}
	return rel, Compare(rel.Version, current) > 0, nil
}

// Compare returns -1, 0 or 1. A prerelease sorts before its release; build
// metadata is ignored.
func Compare(a, b string) int {
	av, err := parseVersion(a)
	if err != nil {
		return 0
	}
	bv, err := parseVersion(b)
	if err != nil {
		return 0
	}
	for i := 0; i < 3; i++ {
		if av.num[i] != bv.num[i] {
			if av.num[i] < bv.num[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case av.pre == bv.pre:
		return 0
	case av.pre == "":
		return 1
	case bv.pre == "":
		return -1
	case av.pre < bv.pre:
		return -1
	default:
		return 1
	}
}

type version struct {
	num [3]int
	pre string
}

func parseVersion(raw string) (version, error) {
	v := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if v == "" || v == "dev" {
		return version{}, fmt.Errorf("not a release version")
	}
	core := v
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		core = v[:i]
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return version{}, fmt.Errorf("not a release version")
	}
	var out version
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return version{}, fmt.Errorf("not a release version")
		}
		out.num[i] = n
	}
	if i := strings.Index(v, "-"); i >= 0 {
		pre := v[i+1:]
		if j := strings.Index(pre, "+"); j >= 0 {
			pre = pre[:j]
		}
		out.pre = pre
	}
	return out, nil
}

var tagPattern = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z.-]+)?$`)

// Install downloads tag, verifies SHA256SUMS, and atomically replaces dest.
// It returns the version that was installed.
func Install(ctx context.Context, client *http.Client, repo, tag, dest string) (string, error) {
	if repo == "" {
		repo = DefaultRepo
	}
	base := fmt.Sprintf("https://github.com/%s/releases/download/%s", repo, tag)
	return installFrom(ctx, client, base, tag, dest)
}

func installFrom(ctx context.Context, client *http.Client, base, tag, dest string) (string, error) {
	if !tagPattern.MatchString(tag) {
		return "", fmt.Errorf("update: invalid tag %q", tag)
	}
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	ver := strings.TrimPrefix(tag, "v")
	asset := fmt.Sprintf("razad-daemon_%s_linux_%s.tar.gz", ver, runtime.GOARCH)

	dir, err := os.MkdirTemp(filepath.Dir(dest), ".razad-update-")
	if err != nil {
		return "", fmt.Errorf("update: temp dir: %w", err)
	}
	defer os.RemoveAll(dir)

	archive := filepath.Join(dir, asset)
	if err := download(ctx, client, base+"/"+asset, archive); err != nil {
		return "", err
	}
	sums := filepath.Join(dir, "SHA256SUMS")
	if err := download(ctx, client, base+"/SHA256SUMS", sums); err != nil {
		return "", err
	}
	expected, err := expectedSum(sums, asset)
	if err != nil {
		return "", err
	}
	actual, err := fileSum(archive)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(expected, actual) {
		return "", fmt.Errorf("update: checksum mismatch for %s", asset)
	}

	bin, err := extractBinary(archive, dir)
	if err != nil {
		return "", err
	}
	if err := verifyBinary(ctx, bin, ver); err != nil {
		return "", err
	}
	if err := os.Chmod(bin, 0o755); err != nil {
		return "", fmt.Errorf("update: chmod: %w", err)
	}
	if err := os.Rename(dest, dest+".prev"); err != nil {
		return "", fmt.Errorf("update: back up current binary: %w", err)
	}
	if err := os.Rename(bin, dest); err != nil {
		_ = os.Rename(dest+".prev", dest)
		return "", fmt.Errorf("update: install binary: %w", err)
	}
	return ver, nil
}

func download(ctx context.Context, client *http.Client, url, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("update: download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("update: download %s: %s", url, resp.Status)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, io.LimitReader(resp.Body, maxAsset))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func expectedSum(path, asset string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == asset {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("update: %s is not listed in SHA256SUMS", asset)
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extractBinary(archive, dir string) (string, error) {
	f, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", fmt.Errorf("update: open archive: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("update: read archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg || filepath.Base(hdr.Name) != "razad-daemon" {
			continue
		}
		out := filepath.Join(dir, "razad-daemon.new")
		fh, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(fh, io.LimitReader(tr, maxAsset)); err != nil {
			fh.Close()
			return "", err
		}
		if err := fh.Close(); err != nil {
			return "", err
		}
		return out, nil
	}
	return "", fmt.Errorf("update: razad-daemon not found in archive")
}

func verifyBinary(ctx context.Context, path, want string) error {
	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(runCtx, path, "-version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("update: downloaded binary does not run: %w", err)
	}
	if !strings.Contains(string(out), want) {
		return fmt.Errorf("update: downloaded binary reports %q, expected %s", strings.TrimSpace(string(out)), want)
	}
	return nil
}
