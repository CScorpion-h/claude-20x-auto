// Package claudeoauth 对齐 sub2api Claude OAuth：
//
//	generate-auth-url（PKCE + 授权链接）
//	→ 用 sessionKey 自动完成授权（等同 cookie-auth 内部步骤）
//	→ platform.claude.com/v1/oauth/token 换 access_token/refresh_token
package claudeoauth

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	http "github.com/bogdanfinn/fhttp"

	"github.com/claude-20max-auto/claude-sepa/internal/fingerprint"
	"github.com/claude-20max-auto/claude-sepa/internal/tlsbrowser"
)

const (
	ClientID    = "9d1c250a-e61b-44d9-88ed-5944d1962f5e"
	AuthorizeURL = "https://claude.ai/oauth/authorize"
	TokenURL     = "https://platform.claude.com/v1/oauth/token"
	RedirectURI  = "https://platform.claude.com/oauth/code/callback"
	ClaudeBase   = "https://claude.ai"

	// ScopeOAuth：浏览器 generate-auth-url 使用（含 org:create_api_key）
	ScopeOAuth = "org:create_api_key user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload"
	// ScopeAPI：内部 /v1/oauth/{org}/authorize（不含 org:create_api_key）
	ScopeAPI = "user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload"
)

// AuthSession 对齐 sub2api generate-auth-url 返回的会话。
type AuthSession struct {
	SessionID    string
	State        string
	CodeVerifier string
	Scope        string
	AuthURL      string
}

// TokenInfo 对齐 sub2api exchange-code / cookie-auth 返回，可作 credentials。
type TokenInfo struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	ExpiresAt    int64  `json:"expires_at"`
	Scope        string `json:"scope,omitempty"`
	OrgUUID      string `json:"org_uuid,omitempty"`
	AccountUUID  string `json:"account_uuid,omitempty"`
	EmailAddress string `json:"email_address,omitempty"`
}

func (t *TokenInfo) AsMap() map[string]any {
	if t == nil {
		return nil
	}
	m := map[string]any{
		"access_token":  t.AccessToken,
		"refresh_token": t.RefreshToken,
		"token_type":    first(t.TokenType, "Bearer"),
		"expires_in":    t.ExpiresIn,
		"expires_at":    t.ExpiresAt,
		"scope":         first(t.Scope, ScopeAPI),
	}
	if t.OrgUUID != "" {
		m["org_uuid"] = t.OrgUUID
	}
	if t.AccountUUID != "" {
		m["account_uuid"] = t.AccountUUID
	}
	if t.EmailAddress != "" {
		m["email_address"] = t.EmailAddress
	}
	return m
}

// GenerateAuthURL 对齐 POST /admin/accounts/generate-auth-url。
func GenerateAuthURL(browserScope bool) (*AuthSession, error) {
	scope := ScopeAPI
	if browserScope {
		scope = ScopeOAuth
	}
	state, err := randomB64URL(32)
	if err != nil {
		return nil, err
	}
	verifier, err := randomB64URL(32)
	if err != nil {
		return nil, err
	}
	sid, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	challenge := s256Challenge(verifier)
	authURL := BuildAuthorizationURL(state, challenge, scope)
	return &AuthSession{
		SessionID:    sid,
		State:        state,
		CodeVerifier: verifier,
		Scope:        scope,
		AuthURL:      authURL,
	}, nil
}

// BuildAuthorizationURL 对齐 sub2api oauth.BuildAuthorizationURL。
func BuildAuthorizationURL(state, codeChallenge, scope string) string {
	encRedirect := url.QueryEscape(RedirectURI)
	encScope := strings.ReplaceAll(url.QueryEscape(scope), "%20", "+")
	return fmt.Sprintf("%s?code=true&client_id=%s&response_type=code&redirect_uri=%s&scope=%s&code_challenge=%s&code_challenge_method=S256&state=%s",
		AuthorizeURL, ClientID, encRedirect, encScope, codeChallenge, state)
}

// ExchangeSessionKey 完整链路（自动化）：
//  1. generate-auth-url 同款 PKCE / AuthURL
//  2. 用 sessionKey Cookie 调内部 authorize 拿 code（等同 cookie-auth）
//  3. token 端点换 oat/ort
func ExchangeSessionKey(sessionKey, proxyURL, orgHint string) (*TokenInfo, *AuthSession, error) {
	sessionKey = strings.TrimSpace(sessionKey)
	if sessionKey == "" {
		return nil, nil, fmt.Errorf("缺少 sessionKey")
	}
	// 浏览器链接用 ScopeOAuth；内部 authorize 用 ScopeAPI
	sess, err := GenerateAuthURL(true)
	if err != nil {
		return nil, nil, err
	}
	apiSess := *sess
	apiSess.Scope = ScopeAPI
	apiSess.AuthURL = BuildAuthorizationURL(sess.State, s256Challenge(sess.CodeVerifier), ScopeAPI)

	cli, err := newHTTP(proxyURL)
	if err != nil {
		return nil, sess, err
	}
	cli.SetSessionKey(sessionKey)

	orgUUID := strings.TrimSpace(orgHint)
	if orgUUID == "" {
		orgUUID, err = getOrgUUID(cli)
		if err != nil {
			return nil, sess, fmt.Errorf("获取组织: %w", err)
		}
	}

	code, err := getAuthorizationCode(cli, orgUUID, apiSess.Scope, s256Challenge(sess.CodeVerifier), sess.State)
	if err != nil {
		return nil, sess, fmt.Errorf("oauth authorize: %w", err)
	}
	info, err := exchangeCode(cli, code, sess.CodeVerifier, sess.State)
	if err != nil {
		return nil, sess, fmt.Errorf("token exchange: %w", err)
	}
	if info.OrgUUID == "" {
		info.OrgUUID = orgUUID
	}
	return info, sess, nil
}

func newHTTP(proxyURL string) (*tlsbrowser.Client, error) {
	sess := fingerprint.NewSession()
	return tlsbrowser.New(proxyURL, sess, 60*time.Second)
}

func getOrgUUID(cli *tlsbrowser.Client) (string, error) {
	req, err := http.NewRequest(http.MethodGet, ClaudeBase+"/api/organizations", nil)
	if err != nil {
		return "", err
	}
	cli.ApplyHeaders(req, ClaudeBase+"/")
	req.Header.Del("content-type")
	resp, err := cli.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(data), 300))
	}
	var orgs []struct {
		UUID      string  `json:"uuid"`
		Name      string  `json:"name"`
		RavenType *string `json:"raven_type"`
	}
	if err := json.Unmarshal(data, &orgs); err != nil {
		return "", err
	}
	if len(orgs) == 0 {
		return "", fmt.Errorf("无 organizations")
	}
	for _, o := range orgs {
		if o.RavenType != nil && *o.RavenType == "team" {
			return o.UUID, nil
		}
	}
	return orgs[0].UUID, nil
}

func getAuthorizationCode(cli *tlsbrowser.Client, orgUUID, scope, codeChallenge, state string) (string, error) {
	body := map[string]any{
		"response_type":         "code",
		"client_id":             ClientID,
		"organization_uuid":     orgUUID,
		"redirect_uri":          RedirectURI,
		"scope":                 scope,
		"state":                 state,
		"code_challenge":        codeChallenge,
		"code_challenge_method": "S256",
	}
	raw, _ := json.Marshal(body)
	u := fmt.Sprintf("%s/v1/oauth/%s/authorize", ClaudeBase, orgUUID)
	req, err := http.NewRequest(http.MethodPost, u, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	cli.ApplyHeaders(req, ClaudeBase+"/new")
	req.Header.Set("Origin", ClaudeBase)
	req.Header.Set("Referer", ClaudeBase+"/new")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")

	resp, err := cli.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(data), 400))
	}
	var result struct {
		RedirectURI string `json:"redirect_uri"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return "", err
	}
	if result.RedirectURI == "" {
		return "", fmt.Errorf("无 redirect_uri")
	}
	code, st := parseRedirect(result.RedirectURI)
	if code == "" {
		return "", fmt.Errorf("redirect 无 code: %s", truncate(result.RedirectURI, 200))
	}
	if st == "" {
		st = state
	}
	return code + "#" + st, nil
}

func exchangeCode(cli *tlsbrowser.Client, codeWithState, verifier, fallbackState string) (*TokenInfo, error) {
	authCode := codeWithState
	codeState := fallbackState
	if i := strings.Index(codeWithState, "#"); i >= 0 {
		authCode = codeWithState[:i]
		if codeWithState[i+1:] != "" {
			codeState = codeWithState[i+1:]
		}
	}
	body := map[string]any{
		"code":          authCode,
		"grant_type":    "authorization_code",
		"client_id":     ClientID,
		"redirect_uri":  RedirectURI,
		"code_verifier": verifier,
	}
	if codeState != "" {
		body["state"] = codeState
	}
	raw, _ := json.Marshal(body)
	req, err := http.NewRequest(http.MethodPost, TokenURL, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "axios/1.13.6")

	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(data), 400))
	}
	var tr struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int64  `json:"expires_in"`
		Scope        string `json:"scope"`
		Account      *struct {
			UUID         string `json:"uuid"`
			EmailAddress string `json:"email_address"`
		} `json:"account"`
		Organization *struct {
			UUID string `json:"uuid"`
		} `json:"organization"`
	}
	if err := json.Unmarshal(data, &tr); err != nil {
		return nil, err
	}
	if tr.AccessToken == "" || tr.RefreshToken == "" {
		return nil, fmt.Errorf("缺少 access_token/refresh_token")
	}
	info := &TokenInfo{
		AccessToken:  tr.AccessToken,
		RefreshToken: tr.RefreshToken,
		TokenType:    first(tr.TokenType, "Bearer"),
		ExpiresIn:    tr.ExpiresIn,
		ExpiresAt:    time.Now().Unix() + tr.ExpiresIn,
		Scope:        first(tr.Scope, ScopeAPI),
	}
	if tr.Account != nil {
		info.AccountUUID = tr.Account.UUID
		info.EmailAddress = tr.Account.EmailAddress
	}
	if tr.Organization != nil {
		info.OrgUUID = tr.Organization.UUID
	}
	return info, nil
}

func parseRedirect(redirect string) (code, state string) {
	if i := strings.Index(redirect, "?"); i >= 0 {
		q := redirect[i+1:]
		for _, part := range strings.Split(q, "&") {
			kv := strings.SplitN(part, "=", 2)
			if len(kv) != 2 {
				continue
			}
			switch kv[0] {
			case "code":
				code, _ = url.QueryUnescape(kv[1])
			case "state":
				state, _ = url.QueryUnescape(kv[1])
			}
		}
		return code, state
	}
	return "", ""
}

func s256Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return strings.TrimRight(base64.URLEncoding.EncodeToString(sum[:]), "=")
}

func randomB64URL(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return strings.TrimRight(base64.URLEncoding.EncodeToString(b), "="), nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func first(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
