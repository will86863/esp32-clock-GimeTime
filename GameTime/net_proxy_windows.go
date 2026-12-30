//go:build windows

package main

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"
)

// newWindowsAwareHTTPClient 自动识别 Windows 系统代理（如 FlClash / Clash 127.0.0.1:7890），
// 并在代理端口未监听时自动无感回退直连，彻底解决 Go 标准库默认不读注册表代理导致 Cloudflare 域名连接失败的问题。
func newWindowsAwareHTTPClient(timeout time.Duration) *http.Client {
	tr := &http.Transport{
		Proxy:                 windowsRegistryOrEnvProxy,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
	}
}

func windowsRegistryOrEnvProxy(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	host := strings.ToLower(req.URL.Hostname())
	if host == "127.0.0.1" || host == "localhost" || strings.HasPrefix(host, "192.168.") || strings.HasPrefix(host, "10.") {
		return nil, nil
	}
	if u, err := http.ProxyFromEnvironment(req); err == nil && u != nil {
		return u, nil
	}

	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return nil, nil
	}
	defer k.Close()

	enabled, _, err := k.GetIntegerValue("ProxyEnable")
	if err != nil || enabled == 0 {
		return nil, nil
	}
	raw, _, err := k.GetStringValue("ProxyServer")
	if err != nil || strings.TrimSpace(raw) == "" {
		return nil, nil
	}

	proxyAddr := parseWindowsProxyServer(raw, req.URL.Scheme)
	if proxyAddr == "" {
		return nil, nil
	}
	if !strings.Contains(proxyAddr, "://") {
		proxyAddr = "http://" + proxyAddr
	}
	u, err := url.Parse(proxyAddr)
	if err != nil || u.Host == "" {
		return nil, nil
	}

	// 快速探测本机代理端口是否真的存活（防止关掉代理软件后残留注册表项导致断网）
	conn, dialErr := net.DialTimeout("tcp", u.Host, 250*time.Millisecond)
	if dialErr != nil {
		return nil, nil
	}
	_ = conn.Close()
	return u, nil
}

func parseWindowsProxyServer(raw, scheme string) string {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "=") {
		return raw
	}
	parts := strings.Split(raw, ";")
	var fallback string
	for _, p := range parts {
		kv := strings.SplitN(strings.TrimSpace(p), "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		v := strings.TrimSpace(kv[1])
		if v == "" {
			continue
		}
		if k == strings.ToLower(scheme) || (scheme == "https" && k == "http") {
			return v
		}
		if fallback == "" {
			fallback = v
		}
	}
	return fallback
}
