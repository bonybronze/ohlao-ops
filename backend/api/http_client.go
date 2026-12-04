package api

import (
	"net/http"
	"sync"
	"time"
)

var (
	sharedOutboundTransportOnce sync.Once
	sharedOutboundTransport     *http.Transport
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
		t.MaxIdleConns = 64
		t.MaxIdleConnsPerHost = 12
		t.IdleConnTimeout = 90 * time.Second
		t.TLSHandshakeTimeout = 8 * time.Second
		sharedOutboundTransport = t
	})
	return sharedOutboundTransport
}

// sharedOutboundClient 返回复用池化 Transport 的外呼 HTTP 客户端。
func sharedOutboundClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: getSharedOutboundTransport(),
	}
}
