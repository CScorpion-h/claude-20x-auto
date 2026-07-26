package fingerprint

import (
	"net/http"
	"net/url"
)

// ApplyRequestHeaders 将指纹应用到 HTTP 请求（对齐 HAR auth 请求头）。
func (s *Session) ApplyRequestHeaders(req *http.Request, referer string) {
	if s == nil {
		return
	}
	p := s.Profile
	if referer == "" {
		referer = "https://claude.ai/login?returnTo=%2Fonboarding%3F"
	}
	h := req.Header
	h.Set("Accept", "*/*")
	h.Set("Accept-Language", p.AcceptLanguage)
	h.Set("Content-Type", "application/json")
	h.Set("Origin", "https://claude.ai")
	h.Set("Referer", referer)
	h.Set("User-Agent", p.UserAgent)
	h.Set("sec-ch-ua", p.SecChUA)
	h.Set("sec-ch-ua-mobile", p.SecChUAMobile)
	h.Set("sec-ch-ua-platform", p.SecChUAPlatform)
	h.Set("sec-fetch-dest", "empty")
	h.Set("sec-fetch-mode", "cors")
	h.Set("sec-fetch-site", "same-origin")
	h.Set("anthropic-device-id", s.DeviceID)
	h.Set("anthropic-anonymous-id", s.AnonymousID)
	h.Set("anthropic-client-sha", p.ClientSHA)
	h.Set("anthropic-client-version", p.ClientVersion)
	h.Set("anthropic-client-build", p.ClientBuild)
	h.Set("anthropic-client-platform", p.ClientPlatform)
	h.Set("x-activity-session-id", s.ActivitySessionID)
	h.Set("x-datadog-origin", "rum")
}

// SeedBaseCookies 在 jar 写入登录前基础 cookie（不含 cf_clearance，需访问页面后由服务端下发）。
func (s *Session) SeedBaseCookies(jar http.CookieJar, baseURL string) {
	if s == nil || jar == nil {
		return
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return
	}
	jar.SetCookies(u, []*http.Cookie{
		{Name: "anthropic-device-id", Value: s.DeviceID, Path: "/", Domain: "claude.ai"},
		{Name: "ajs_anonymous_id", Value: s.AjsAnonymousID(), Path: "/", Domain: "claude.ai"},
		{Name: "activitySessionId", Value: s.ActivitySessionID, Path: "/", Domain: "claude.ai"},
		{Name: "CH-prefers-color-scheme", Value: "light", Path: "/", Domain: "claude.ai"},
	})
}
