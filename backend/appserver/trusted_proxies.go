package appserver

import (
	"bufio"
	"encoding/hex"
	"net"
	"os"
	"strings"
)

const (
	procNetRoutePath  = "/proc/net/route"
	dockerEnvPath     = "/.dockerenv"
	podmanEnvPath     = "/run/.containerenv"
	procOneCgroupPath = "/proc/1/cgroup"
)

// effectiveTrustedProxies 返回实际生效的可信反代列表。
//
// 显式配置时完全以配置为准；留空时默认只信任回环。若进程运行在容器里，
// 会额外信任容器默认网关：Docker 端口映射（userland proxy/NAT）会把宿主机
// 反向代理的请求源地址改写成网关地址，若不信任它，所有用户会被记为同一个
// 客户端 IP，登录限速/审计/安全事件也都会按网关 IP 计数。
func effectiveTrustedProxies(configured []string) []string {
	return mergeTrustedProxies(configured, containerGatewayProxies())
}

func mergeTrustedProxies(configured []string, containerGateways []string) []string {
	if len(configured) > 0 {
		return configured
	}
	proxies := append([]string{}, DefaultTrustedProxies()...)
	for _, gateway := range containerGateways {
		if gateway == "" {
			continue
		}
		exists := false
		for _, existing := range proxies {
			if existing == gateway {
				exists = true
				break
			}
		}
		if !exists {
			proxies = append(proxies, gateway)
		}
	}
	return proxies
}

func containerGatewayProxies() []string {
	if !runningInContainer() {
		return nil
	}
	data, err := os.ReadFile(procNetRoutePath)
	if err != nil {
		return nil
	}
	return parseDefaultRouteGateways(string(data))
}

func runningInContainer() bool {
	if fileExists(dockerEnvPath) || fileExists(podmanEnvPath) {
		return true
	}
	if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
		return true
	}
	data, err := os.ReadFile(procOneCgroupPath)
	if err != nil {
		return false
	}
	content := strings.ToLower(string(data))
	for _, marker := range []string{"docker", "kubepods", "containerd", "podman", "lxc"} {
		if strings.Contains(content, marker) {
			return true
		}
	}
	return false
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// parseDefaultRouteGateways 解析 Linux /proc/net/route，返回 IPv4 默认路由网关 /32。
func parseDefaultRouteGateways(content string) []string {
	seen := map[string]struct{}{}
	var gateways []string
	scanner := bufio.NewScanner(strings.NewReader(content))
	first := true
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if first {
			first = false
			continue
		}
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[1] != "00000000" || fields[2] == "00000000" {
			continue
		}
		raw, err := hex.DecodeString(fields[2])
		if err != nil || len(raw) != 4 {
			continue
		}
		ip := net.IPv4(raw[3], raw[2], raw[1], raw[0]).String()
		cidr := ip + "/32"
		if _, ok := seen[cidr]; ok {
			continue
		}
		seen[cidr] = struct{}{}
		gateways = append(gateways, cidr)
	}
	return gateways
}
