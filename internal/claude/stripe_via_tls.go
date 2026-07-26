package claude

import (
	"fmt"
	"io"
	"net/url"
	"strings"

	http "github.com/bogdanfinn/fhttp"

	"github.com/claude-20max-auto/claude-sepa/internal/stripechk"
)

// PostStripeForm 经本账号 TLS 客户端发 Stripe 请求（与 claude.ai 共用 sticky 代理会话，不再二次 SOCKS 鉴权）。
func (c *Client) PostStripeForm(path string, values url.Values) ([]byte, error) {
	if c == nil || c.TLS == nil {
		return nil, fmt.Errorf("缺少 TLS 客户端")
	}
	if values == nil {
		values = url.Values{}
	}
	body := values.Encode()
	u := stripechk.APIBase + path
	req, err := http.NewRequest(http.MethodPost, u, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	// Stripe.js 风格头；不要套 Claude ApplyHeaders（会带 anthropic 特有头）
	ua := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/138.0.0.0 Safari/537.36"
	if c.Session != nil && c.Session.Profile.UserAgent != "" {
		ua = c.Session.Profile.UserAgent
	}
	req.Header = http.Header{
		"accept":             {"application/json"},
		"content-type":       {"application/x-www-form-urlencoded"},
		"origin":             {"https://js.stripe.com"},
		"referer":            {"https://js.stripe.com/"},
		"user-agent":         {ua},
		"sec-fetch-dest":     {"empty"},
		"sec-fetch-mode":     {"cors"},
		"sec-fetch-site":     {"same-site"},
		"accept-language":    {"en-US,en;q=0.9"},
	}

	resp, err := c.TLS.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("stripe %s -> HTTP %d: %s", path, resp.StatusCode, truncate(string(data), 800))
	}
	return data, nil
}

func (c *Client) newStripeClient(pk string) *stripechk.Client {
	return stripechk.NewWithPoster(pk, c.PostStripeForm)
}
