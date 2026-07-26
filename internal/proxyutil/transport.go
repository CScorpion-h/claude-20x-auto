package proxyutil

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/proxy"
)

// Normalize 支持:
//   socks5://user:pass@host:port
//   http://user:pass@host:port
//   user:pass@host:port
//   host:port
func Normalize(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("代理为空")
	}
	if !strings.Contains(raw, "://") {
		if strings.Count(raw, "@") >= 1 || strings.Count(raw, ":") >= 1 {
			raw = "http://" + raw
		} else {
			return "", fmt.Errorf("无法识别代理格式: %s", raw)
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return "", fmt.Errorf("不支持的代理协议: %s", u.Scheme)
	}
	if u.Host == "" {
		return "", fmt.Errorf("代理缺少 host")
	}
	return u.String(), nil
}

func NewHTTPClient(proxyURL string, timeout time.Duration, jar http.CookieJar) (*http.Client, error) {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	transport, err := NewTransport(proxyURL)
	if err != nil {
		return nil, err
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		Jar:       jar,
	}, nil
}

func NewTransport(proxyURL string) (*http.Transport, error) {
	base := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   20 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		// sticky SOCKS 常限同 sid 并发；禁 keep-alive 减少隧道占坑
		DisableKeepAlives: true,
	}
	if strings.TrimSpace(proxyURL) == "" {
		return base, nil
	}
	norm, err := Normalize(proxyURL)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(norm)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		base.Proxy = http.ProxyURL(u)
		return base, nil
	case "socks5", "socks5h":
		var auth *proxy.Auth
		if u.User != nil {
			pass, _ := u.User.Password()
			auth = &proxy.Auth{User: u.User.Username(), Password: pass}
		}
		dialer, err := proxy.SOCKS5("tcp", u.Host, auth, proxy.Direct)
		if err != nil {
			return nil, err
		}
		base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if d, ok := dialer.(proxy.ContextDialer); ok {
				return d.DialContext(ctx, network, addr)
			}
			return dialer.Dial(network, addr)
		}
		return base, nil
	default:
		return nil, fmt.Errorf("不支持的代理协议: %s", u.Scheme)
	}
}

var egressEndpoints = []string{
	"https://api.ipify.org?format=json",
	"https://api64.ipify.org?format=json",
	"https://ifconfig.me/ip",
}

// Probe 用代理访问探测 URL，返回出口侧可见的结果摘要。
func Probe(proxyURL, probeURL string, timeout time.Duration) (map[string]any, error) {
	if probeURL == "" {
		probeURL = egressEndpoints[0]
	}
	client, err := NewHTTPClient(proxyURL, timeout, nil)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	resp, err := client.Get(probeURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	buf := make([]byte, 512)
	n, _ := resp.Body.Read(buf)
	body := strings.TrimSpace(string(buf[:n]))
	return map[string]any{
		"status":   resp.StatusCode,
		"latency":  time.Since(start).Milliseconds(),
		"body":     body,
		"exitIp":   extractExitIP(body),
		"proxy":    proxyURL,
		"probeURL": probeURL,
		"ok":       resp.StatusCode > 0 && resp.StatusCode < 400,
	}, nil
}

// ProbeEgress 对齐 gpt-register test_proxy_egress：多端点探测出口 IP。
func ProbeEgress(proxyURL string, timeout time.Duration) (map[string]any, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	norm, err := Normalize(proxyURL)
	if err != nil {
		return nil, err
	}
	client, err := NewHTTPClient(norm, timeout, nil)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	var lastErr error
	for _, endpoint := range egressEndpoints {
		resp, err := client.Get(endpoint)
		if err != nil {
			lastErr = err
			continue
		}
		buf := make([]byte, 512)
		n, _ := resp.Body.Read(buf)
		resp.Body.Close()
		body := strings.TrimSpace(string(buf[:n]))
		if resp.StatusCode >= 400 {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		ip := extractExitIP(body)
		if ip == "" {
			lastErr = fmt.Errorf("egress response has no ip")
			continue
		}
		return map[string]any{
			"ok":        true,
			"status":    resp.StatusCode,
			"latencyMs": time.Since(start).Milliseconds(),
			"exitIp":    ip,
			"ip":        ip,
			"proxy":     norm,
			"provider":  endpoint,
		}, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("egress lookup failed")
	}
	return map[string]any{
		"ok":        false,
		"latencyMs": time.Since(start).Milliseconds(),
		"proxy":     norm,
		"error":     lastErr.Error(),
	}, lastErr
}

func extractExitIP(body string) string {
	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}
	if strings.HasPrefix(body, "{") {
		var m map[string]any
		if json.Unmarshal([]byte(body), &m) == nil {
			for _, k := range []string{"ip", "origin", "query"} {
				if v, ok := m[k].(string); ok {
					v = strings.TrimSpace(v)
					if v != "" {
						// origin 可能是 "1.2.3.4, 5.6.7.8"
						if i := strings.Index(v, ","); i >= 0 {
							v = strings.TrimSpace(v[:i])
						}
						return v
					}
				}
			}
		}
	}
	// 纯文本 IP
	if net.ParseIP(body) != nil {
		return body
	}
	return ""
}
