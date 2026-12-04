package outbound

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var allowPrivateTargetsForTest atomic.Bool

// SetAllowPrivateTargetsForTest toggles SSRF private/loopback IP blocking for unit tests
// using httptest.NewServer. Callers should defer the returned restore function.
func SetAllowPrivateTargetsForTest(allow bool) func() {
	prev := allowPrivateTargetsForTest.Swap(allow)
	return func() {
		allowPrivateTargetsForTest.Store(prev)
	}
}

// AllowPrivateTargetsEnabled reports whether the test-only SSRF bypass hook is active.
func AllowPrivateTargetsEnabled() bool {
	return allowPrivateTargetsForTest.Load()
}

var metadataIP = net.ParseIP("169.254.169.254")

// ValidateTargetIP rejects loopback, private, link-local, multicast, unspecified,
// and cloud metadata addresses unless the test hook is enabled.
func ValidateTargetIP(ip net.IP) error {
	if allowPrivateTargetsForTest.Load() {
		return nil
	}
	if ip == nil {
		return errors.New("outbound target IP is empty")
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified() ||
		!ip.IsGlobalUnicast() ||
		(metadataIP != nil && ip.Equal(metadataIP)) {
		return fmt.Errorf("outbound target IP %s is blocked by SSRF policy", ip.String())
	}
	return nil
}

// ValidateOutboundURL validates scheme (http/https), non-empty host, and blocks
// obviously internal hostnames or blocked literal IPs before dialing.
func ValidateOutboundURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("outbound url is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid outbound url: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("unsupported outbound url scheme %q: only http and https are allowed", u.Scheme)
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return nil, errors.New("outbound url host is required")
	}
	if !allowPrivateTargetsForTest.Load() {
		lowerHost := strings.ToLower(strings.TrimSuffix(host, "."))
		if lowerHost == "localhost" ||
			strings.HasSuffix(lowerHost, ".localhost") ||
			strings.HasSuffix(lowerHost, ".local") ||
			strings.HasSuffix(lowerHost, ".internal") {
			return nil, fmt.Errorf("outbound host %q is blocked by SSRF policy", host)
		}
		if ip := net.ParseIP(host); ip != nil {
			if err := ValidateTargetIP(ip); err != nil {
				return nil, err
			}
		}
	}
	return u, nil
}

// NewSafeDialContext returns a DialContext function that resolves DNS once, validates
// every resolved IP against SSRF rules, and dials the validated IP directly to prevent
// DNS rebinding.
func NewSafeDialContext(dialer *net.Dialer, resolver *net.Resolver) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if dialer == nil {
		dialer = &net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}
	}
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("invalid dial address %q: %w", addr, err)
		}
		if _, err := strconv.Atoi(port); err != nil {
			return nil, fmt.Errorf("invalid dial port %q: %w", port, err)
		}

		if ip := net.ParseIP(host); ip != nil {
			if err := ValidateTargetIP(ip); err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}

		if !allowPrivateTargetsForTest.Load() {
			lowerHost := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
			if lowerHost == "localhost" ||
				strings.HasSuffix(lowerHost, ".localhost") ||
				strings.HasSuffix(lowerHost, ".local") ||
				strings.HasSuffix(lowerHost, ".internal") {
				return nil, fmt.Errorf("outbound host %q is blocked by SSRF policy", host)
			}
		}

		ips, err := resolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("resolve outbound host %q: %w", host, err)
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("resolve outbound host %q: no addresses returned", host)
		}

		var chosen net.IP
		for _, ipAddr := range ips {
			if err := ValidateTargetIP(ipAddr.IP); err != nil {
				return nil, err
			}
			if chosen == nil {
				chosen = ipAddr.IP
			}
		}
		if chosen == nil {
			return nil, fmt.Errorf("no valid outbound IP for host %q", host)
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(chosen.String(), port))
	}
}

// NewSafeTransport constructs a bounded *http.Transport protected against SSRF and DNS rebinding.
func NewSafeTransport(dialTimeout, tlsTimeout, responseHeaderTimeout time.Duration) *http.Transport {
	dialer := &net.Dialer{
		Timeout:   dialTimeout,
		KeepAlive: 30 * time.Second,
	}
	return &http.Transport{
		DialContext:           NewSafeDialContext(dialer, nil),
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   tlsTimeout,
		ResponseHeaderTimeout: responseHeaderTimeout,
	}
}

// SafeRedirectCheck blocks HTTP redirects to disallowed schemes or blocked hosts/IPs.
func SafeRedirectCheck(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("stopped after 5 redirects")
	}
	if req == nil || req.URL == nil {
		return errors.New("missing redirect url")
	}
	_, err := ValidateOutboundURL(req.URL.String())
	return err
}
