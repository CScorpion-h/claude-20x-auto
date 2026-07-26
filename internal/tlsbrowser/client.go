package tlsbrowser

import (
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	http "github.com/bogdanfinn/fhttp"
	tls_client "github.com/bogdanfinn/tls-client"
	"github.com/bogdanfinn/tls-client/profiles"
	"golang.org/x/net/proxy"

	"github.com/claude-20max-auto/claude-sepa/internal/fingerprint"
)

// Client 带 Chrome TLS 指纹的 HTTP 客户端（一账号一实例）。
type Client struct {
	Inner   tls_client.HttpClient
	Session *fingerprint.Session
}

func resolveProfile(name string) profiles.ClientProfile {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "chrome_146", "chrome146":
		return profiles.Chrome_146
	case "chrome_144", "chrome144":
		return profiles.Chrome_144
	case "chrome_133", "chrome133":
		return profiles.Chrome_133
	case "chrome_131", "chrome131":
		return profiles.Chrome_131
	case "chrome_124", "chrome124":
		return profiles.Chrome_124
	case "chrome_120", "chrome120":
		return profiles.Chrome_120
	default:
		return profiles.Chrome_146
	}
}

func New(proxyURL string, sess *fingerprint.Session, timeout time.Duration) (*Client, error) {
	if sess == nil {
		sess = fingerprint.NewSession()
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	jar := tls_client.NewCookieJar()
	opts := []tls_client.HttpClientOption{
		tls_client.WithTimeoutMilliseconds(int(timeout / time.Millisecond)),
		tls_client.WithClientProfile(resolveProfile(sess.Profile.TLSProfile)),
		tls_client.WithRandomTLSExtensionOrder(),
		tls_client.WithCookieJar(jar),
	}
	proxyURL = strings.TrimSpace(proxyURL)
	if proxyURL != "" {
		if strings.HasPrefix(strings.ToLower(proxyURL), "socks5://") {
			proxyURL = "socks5h://" + proxyURL[len("socks5://"):]
		}
		opts = append(opts, tls_client.WithProxyUrl(proxyURL))
	}
	inner, err := tls_client.NewHttpClient(tls_client.NewNoopLogger(), opts...)
	if err != nil {
		return nil, fmt.Errorf("tls-client: %w", err)
	}
	c := &Client{Inner: inner, Session: sess}
	u, _ := url.Parse("https://claude.ai")
	inner.SetCookies(u, []*http.Cookie{
		{Name: "anthropic-device-id", Value: sess.DeviceID, Path: "/"},
		{Name: "ajs_anonymous_id", Value: sess.AjsAnonymousID(), Path: "/"},
		{Name: "activitySessionId", Value: sess.ActivitySessionID, Path: "/"},
		{Name: "CH-prefers-color-scheme", Value: "light", Path: "/"},
	})
	return c, nil
}

// Warmup 访问登录页，尽量拿到 Cloudflare / 站点 cookie。
func (c *Client) Warmup(returnTo string) error {
	if returnTo == "" {
		returnTo = "/onboarding?"
	}
	page := "https://claude.ai/login?returnTo=" + url.QueryEscape(returnTo)
	req, err := http.NewRequest(http.MethodGet, page, nil)
	if err != nil {
		return err
	}
	c.ApplyHeaders(req, page)
	// 页面导航用 document 语义
	req.Header.Set("accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
	req.Header.Set("sec-fetch-dest", "document")
	req.Header.Set("sec-fetch-mode", "navigate")
	req.Header.Set("sec-fetch-site", "none")
	req.Header.Del("content-type")
	req.Header.Del("origin")

	resp, err := c.Inner.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode >= 500 {
		return fmt.Errorf("warmup HTTP %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) ApplyHeaders(req *http.Request, referer string) {
	if c.Session == nil {
		return
	}
	p := c.Session.Profile
	if referer == "" {
		referer = "https://claude.ai/login?returnTo=%2Fonboarding%3F"
	}
	req.Header = http.Header{
		"accept":                    {"*/*"},
		"accept-language":           {p.AcceptLanguage},
		"content-type":              {"application/json"},
		"origin":                    {"https://claude.ai"},
		"referer":                   {referer},
		"user-agent":                {p.UserAgent},
		"sec-ch-ua":                 {p.SecChUA},
		"sec-ch-ua-mobile":          {p.SecChUAMobile},
		"sec-ch-ua-platform":        {p.SecChUAPlatform},
		"sec-fetch-dest":            {"empty"},
		"sec-fetch-mode":            {"cors"},
		"sec-fetch-site":            {"same-origin"},
		"anthropic-device-id":        {c.Session.DeviceID},
		"anthropic-anonymous-id":    {c.Session.AnonymousID},
		"anthropic-client-sha":      {p.ClientSHA},
		"anthropic-client-version":  {p.ClientVersion},
		"anthropic-client-build":    {p.ClientBuild},
		"anthropic-client-platform": {p.ClientPlatform},
		"x-activity-session-id":     {c.Session.ActivitySessionID},
		"x-datadog-origin":          {"rum"},
		http.HeaderOrderKey: {
			"accept", "accept-language", "content-type", "origin", "referer", "user-agent",
			"sec-ch-ua", "sec-ch-ua-mobile", "sec-ch-ua-platform",
			"sec-fetch-dest", "sec-fetch-mode", "sec-fetch-site",
			"anthropic-device-id", "anthropic-anonymous-id",
			"anthropic-client-sha", "anthropic-client-version", "anthropic-client-build", "anthropic-client-platform",
			"x-activity-session-id", "x-datadog-origin",
		},
	}
}

func (c *Client) Do(req *http.Request) (*http.Response, error) {
	return c.Inner.Do(req)
}

// CloseIdleConnections 释放空闲 SOCKS/HTTP 连接。
func (c *Client) CloseIdleConnections() {
	if c == nil || c.Inner == nil {
		return
	}
	c.Inner.CloseIdleConnections()
}

// GetDialer 返回与 Claude TLS 客户端同一代理会话的 dialer（保持 sticky sid / 出口一致）。
func (c *Client) GetDialer() proxy.ContextDialer {
	if c == nil || c.Inner == nil {
		return nil
	}
	return c.Inner.GetDialer()
}

func (c *Client) GetCookie(name string) string {
	u, _ := url.Parse("https://claude.ai")
	for _, ck := range c.Inner.GetCookies(u) {
		if ck.Name == name {
			return ck.Value
		}
	}
	return ""
}

func (c *Client) SetSessionKey(sessionKey string) {
	if strings.TrimSpace(sessionKey) == "" {
		return
	}
	u, _ := url.Parse("https://claude.ai")
	c.Inner.SetCookies(u, []*http.Cookie{
		{Name: "sessionKey", Value: sessionKey, Path: "/"},
		{Name: "anthropic-device-id", Value: c.Session.DeviceID, Path: "/"},
	})
}

// EnsurePendingLogin 对齐 HAR：send_magic_link 后必须带 pendingLogin=true 再 verify。
func (c *Client) EnsurePendingLogin() {
	u, _ := url.Parse("https://claude.ai")
	if c.GetCookie("pendingLogin") == "true" {
		return
	}
	c.Inner.SetCookies(u, []*http.Cookie{
		{Name: "pendingLogin", Value: "true", Path: "/"},
		{Name: "return-to", Value: "/onboarding?", Path: "/"},
	})
}
