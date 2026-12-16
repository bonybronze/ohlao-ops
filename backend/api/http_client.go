package api

import (
	"context"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/outbound"
)

var (
	sharedOutboundTransportOnce sync.Once
	sharedOutboundTransport     *http.Transport
	safeOutboundTransportOnce   sync.Once
	safeOutboundTransport       *http.Transport
)

func getSharedOutboundTransport() *http.Transport {
	sharedOutboundTransportOnce.Do(func() {
		var t *http.Transport
		if dt, ok := http.DefaultTransport.(*http.Transport); ok && dt != nil {
			t = dt.Clone()
		} else {
			t = &http.Transport{
				Proxy: http.ProxyFromEnvironment,
			}
		}
		t.DialContext = (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext
		t.MaxIdleConns = 64
		t.MaxIdleConnsPerHost = 12
		t.MaxConnsPerHost = 16
		t.IdleConnTimeout = 90 * time.Second
		t.TLSHandshakeTimeout = 8 * time.Second
		t.ResponseHeaderTimeout = 25 * time.Second
		sharedOutboundTransport = t
	})
	return sharedOutboundTransport
}

// getSafeOutboundTransport 返回具备防 SSRF 与防 DNS Rebinding 拨号校验的共享 Transport。
func getSafeOutboundTransport() *http.Transport {
	safeOutboundTransportOnce.Do(func() {
		t := outbound.NewSafeTransport(10*time.Second, 8*time.Second, 20*time.Second)
		t.MaxIdleConns = 64
		t.MaxIdleConnsPerHost = 12
		t.IdleConnTimeout = 90 * time.Second
		safeOutboundTransport = t
	})
	return safeOutboundTransport
}

// SafeOutboundDialContext 返回带 SSRF IP 校验与固定 IP 拨号能力的 DialContext。
func SafeOutboundDialContext() func(ctx context.Context, network, addr string) (net.Conn, error) {
	return outbound.NewSafeDialContext(&net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}, nil)
}

// SetAllowPrivateOutboundForTest 仅供内部测试临时放行环回/私网外呼（如 httptest.NewServer）。
func SetAllowPrivateOutboundForTest(allow bool) func() {
	return outbound.SetAllowPrivateTargetsForTest(allow)
}

// sharedOutboundClient 返回复用池化 Transport 的外呼 HTTP 客户端。
func sharedOutboundClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: getSharedOutboundTransport(),
	}
}

// safeOutboundClient 返回复用防 SSRF Transport 与安全重定向检查的外呼 HTTP 客户端。
func safeOutboundClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		Transport:     getSafeOutboundTransport(),
		CheckRedirect: outbound.SafeRedirectCheck,
	}
}
