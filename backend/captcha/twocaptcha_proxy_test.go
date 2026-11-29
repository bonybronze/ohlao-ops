package captcha

import "testing"

func TestTwoCaptchaTurnstileTaskUsesPublicProxy(t *testing.T) {
	p := &twoCaptcha{cfg: Config{ProxyURL: "socks5://user:pass@proxy.example.com:1080"}}

	task, err := p.turnstileTask("site-key", "https://example.com/login")
	if err != nil {
		t.Fatalf("turnstileTask: %v", err)
	}

	if task["type"] != "TurnstileTask" {
		t.Fatalf("type = %v, want TurnstileTask", task["type"])
	}
	if task["proxyType"] != "socks5" {
		t.Fatalf("proxyType = %v, want socks5", task["proxyType"])
	}
	if task["proxyAddress"] != "proxy.example.com" {
		t.Fatalf("proxyAddress = %v", task["proxyAddress"])
	}
	if task["proxyPort"] != 1080 {
		t.Fatalf("proxyPort = %v", task["proxyPort"])
	}
	if task["proxyLogin"] != "user" || task["proxyPassword"] != "pass" {
		t.Fatalf("proxy auth not preserved")
	}
}

func TestTwoCaptchaTurnstileTaskSkipsLocalProxy(t *testing.T) {
	p := &twoCaptcha{cfg: Config{ProxyURL: "http://token@resin:2260"}}

	task, err := p.turnstileTask("site-key", "https://example.com/login")
	if err != nil {
		t.Fatalf("turnstileTask: %v", err)
	}

	if task["type"] != "TurnstileTaskProxyless" {
		t.Fatalf("type = %v, want TurnstileTaskProxyless", task["type"])
	}
	if _, ok := task["proxyAddress"]; ok {
		t.Fatalf("local proxy should not be sent to 2captcha")
	}
}

func TestTwoCaptchaProxyFieldsRejectsUnsupportedScheme(t *testing.T) {
	if _, _, err := twoCaptchaProxyFields("vless://example.com:443"); err == nil {
		t.Fatal("expected unsupported scheme error")
	}
}
