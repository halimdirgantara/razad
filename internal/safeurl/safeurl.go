// Package safeurl keeps user-supplied outbound URLs away from loopback,
// private, link-local and multicast addresses. It validates at configuration
// time and again at dial time, so a DNS answer change cannot redirect a stored
// webhook or provider URL into the host's own network.
package safeurl

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// ErrBlockedHost is returned when a URL resolves to a non-public address.
var ErrBlockedHost = errors.New("safeurl: destination is not a public address")

func allowPrivate() bool {
	return os.Getenv("RAZAD_ALLOW_PRIVATE_EGRESS") == "1"
}

// isPublic reports whether an address may be dialed. Loopback, private,
// link-local, multicast, unspecified and IPv4-mapped forms are rejected.
func isPublic(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		// 0.0.0.0/8, 100.64/10 (CGNAT), 192.0.0.0/24, 198.18/15, 240/4.
		switch {
		case v4[0] == 0, v4[0] == 10, v4[0] == 127:
			return false
		case v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127:
			return false
		case v4[0] == 169 && v4[1] == 254:
			return false
		case v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31:
			return false
		case v4[0] == 192 && v4[1] == 168:
			return false
		case v4[0] == 192 && v4[1] == 0 && v4[2] == 0:
			return false
		case v4[0] == 198 && (v4[1] == 18 || v4[1] == 19):
			return false
		case v4[0] >= 240:
			return false
		}
	}
	return true
}

// Validate checks the scheme, host and resolved addresses of a raw URL.
func Validate(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, errors.New("safeurl: url must be an absolute http(s) URL")
	}
	if allowPrivate() {
		return u, nil
	}
	// A literal address can be judged here; hostnames are judged at dial time,
	// where the actual answer is used and DNS rebinding is no longer possible.
	if ip := net.ParseIP(u.Hostname()); ip != nil && !isPublic(ip) {
		return nil, ErrBlockedHost
	}
	return u, nil
}

// NewClient returns an HTTP client whose dialer re-checks every resolved
// address and whose redirects are validated again.
func NewClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(address)
				if err != nil {
					return nil, err
				}
				if allowPrivate() {
					return dialer.DialContext(ctx, network, address)
				}
				ips, err := net.LookupIP(host)
				if err != nil {
					return nil, err
				}
				for _, ip := range ips {
					if !isPublic(ip) {
						continue
					}
					conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
					if err == nil {
						return conn, nil
					}
				}
				return nil, ErrBlockedHost
			},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("safeurl: too many redirects")
			}
			if _, err := Validate(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
}
