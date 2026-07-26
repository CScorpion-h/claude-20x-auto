package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	http "github.com/bogdanfinn/fhttp"

	"github.com/claude-20max-auto/claude-sepa/internal/fingerprint"
	"github.com/claude-20max-auto/claude-sepa/internal/tlsbrowser"
)

const (
	BaseURL      = "https://claude.ai"
	DefaultSHA   = fingerprint.DefaultClientSHA
	StripePKLive = "pk_live_51MExQ9BjIQrRQnuxA9s9ahUkfIUHPoc3NFNidarWIUhEpwuc1bdjSJU9medEpVjoP4kTUrV2G8QWdxi9GjRJMUri005KO5xdyD"
)

type Client struct {
	TLS         *tlsbrowser.Client
	Session     *fingerprint.Session
	DeviceID    string
	ClientSHA   string
	SessionKey  string
	OrgUUID     string
	Email       string
	AccountUUID string
	ProxyURL    string
	AuthReferer string
}

type Options struct {
	SessionKey string
	ProxyURL   string
	Timeout    time.Duration
	DeviceID   string
	Session    *fingerprint.Session
	SkipWarmup bool
}

func New(sessionKey string) (*Client, error) {
	return NewWithOptions(Options{SessionKey: sessionKey})
}

func NewWithOptions(opt Options) (*Client, error) {
	sess := opt.Session
	if sess == nil {
		sess = fingerprint.NewSession()
	}
	if opt.DeviceID != "" {
		sess.DeviceID = opt.DeviceID
	}
	tlsCli, err := tlsbrowser.New(opt.ProxyURL, sess, opt.Timeout)
	if err != nil {
		return nil, err
	}
	c := &Client{
		TLS:         tlsCli,
		Session:     sess,
		DeviceID:    sess.DeviceID,
		ClientSHA:   sess.Profile.ClientSHA,
		ProxyURL:    opt.ProxyURL,
		AuthReferer: BaseURL + "/login?returnTo=%2Fonboarding%3F",
	}
	if !opt.SkipWarmup {
		_ = c.TLS.Warmup("/onboarding?")
	}
	if opt.SessionKey != "" {
		if err := c.SetSessionKey(opt.SessionKey); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (c *Client) CloseIdleConnections() {
	if c != nil && c.TLS != nil {
		c.TLS.CloseIdleConnections()
	}
}

func (c *Client) SetSessionKey(sessionKey string) error {
	sessionKey = strings.TrimSpace(sessionKey)
	if sessionKey == "" {
		return fmt.Errorf("sessionKey 为空")
	}
	c.SessionKey = sessionKey
	c.TLS.SetSessionKey(sessionKey)
	return nil
}

func (c *Client) doJSON(method, path string, body any, out any) error {
	status, data, err := c.DoJSONBytes(method, path, body)
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("%s %s -> HTTP %d: %s", method, path, status, truncate(string(data), 800))
	}
	if out == nil || len(data) == 0 || string(data) == "null" {
		return nil
	}
	if err := json.Unmarshal([]byte(data), out); err != nil {
		return fmt.Errorf("解析响应失败: %w; body=%s", err, truncate(data, 400))
	}
	return nil
}

// DoJSONBytes 发送 JSON 并返回原始状态码与 body（用于探测接口字段）。
func (c *Client) DoJSONBytes(method, path string, body any) (int, string, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, "", err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, BaseURL+path, rdr)
	if err != nil {
		return 0, "", err
	}
	referer := BaseURL + "/"
	if strings.Contains(path, "/api/auth/") {
		referer = c.AuthReferer
	}
	c.TLS.ApplyHeaders(req, referer)
	if method == http.MethodGet {
		req.Header.Del("content-type")
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 400 * time.Millisecond)
			// 重建请求 body（Reader 可能已耗尽）
			if body != nil {
				b, _ := json.Marshal(body)
				rdr = bytes.NewReader(b)
				req, err = http.NewRequest(method, BaseURL+path, rdr)
				if err != nil {
					return 0, "", err
				}
				c.TLS.ApplyHeaders(req, referer)
				if method == http.MethodGet {
					req.Header.Del("content-type")
				}
			} else {
				req, err = http.NewRequest(method, BaseURL+path, nil)
				if err != nil {
					return 0, "", err
				}
				c.TLS.ApplyHeaders(req, referer)
				req.Header.Del("content-type")
			}
		}
		resp, err := c.TLS.Do(req)
		if err != nil {
			lastErr = err
			if isTransientNetErr(err) {
				continue
			}
			return 0, "", err
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		if err != nil {
			lastErr = err
			if isTransientNetErr(err) {
				continue
			}
			return resp.StatusCode, "", err
		}
		return resp.StatusCode, string(data), nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("请求失败")
	}
	return 0, "", lastErr
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
