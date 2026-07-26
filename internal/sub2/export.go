package sub2

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// AccountPayload 对齐扩展上传到 sub2api 的账号创建体。
type AccountPayload struct {
	Name               string         `json:"name"`
	Notes              string         `json:"notes,omitempty"`
	Platform           string         `json:"platform"`
	Type               string         `json:"type"`
	Credentials        map[string]any `json:"credentials"`
	Extra              map[string]any `json:"extra"`
	Concurrency        int            `json:"concurrency"`
	Priority           int            `json:"priority"`
	RateMultiplier     float64        `json:"rate_multiplier"`
	GroupIDs           []int          `json:"group_ids,omitempty"`
	AutoPauseOnExpired bool           `json:"auto_pause_on_expired"`
}

// BatchFile 对齐 sub2api「导入导出数据文件」格式（缺此包装会被拒：不是受支持的导出数据文件）。
type BatchFile struct {
	ExportedAt string           `json:"exported_at"`
	Proxies    []map[string]any `json:"proxies"`
	Accounts   []AccountPayload `json:"accounts"`
}

func BuildBatchFile(accounts ...AccountPayload) BatchFile {
	if accounts == nil {
		accounts = []AccountPayload{}
	}
	return BatchFile{
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
		Proxies:    []map[string]any{},
		Accounts:   accounts,
	}
}

type ExportInput struct {
	SessionKey  string
	ProxyURL    string
	Email       string
	OrgUUID     string
	AccountUUID string
	Notes       string
	GroupIDs    []int
	Concurrency int
	ExportJSON  bool // 写批次 JSON（默认 true）
	ExportSKTxt bool // 额外写 email----sessionKey txt
	// OAuthOnly：只换票组装 payload，不写文件（供批量导出合并写盘）
	OAuthOnly bool
	// TokenInfo 若已有 OAuth，优先生效写入 credentials
	TokenInfo map[string]any
}

func BuildAccountPayload(in ExportInput) AccountPayload {
	email := strings.TrimSpace(in.Email)
	name := email
	if name == "" {
		name = "Claude sessionKey " + time.Now().Format("2006-01-02 15:04:05")
	}
	notes := in.Notes
	if notes == "" {
		notes = "Exported by claude-sepa Go protocol"
	}
	concurrency := in.Concurrency
	if concurrency <= 0 {
		concurrency = 10
	}
	groupIDs := in.GroupIDs
	if len(groupIDs) == 0 {
		groupIDs = []int{2}
	}

	creds := normalizeCredentials(in.SessionKey, in.TokenInfo)

	extra := map[string]any{}
	if in.OrgUUID != "" {
		extra["org_uuid"] = in.OrgUUID
	}
	if in.AccountUUID != "" {
		extra["account_uuid"] = in.AccountUUID
	}
	if email != "" {
		extra["email_address"] = email
	}
	for _, k := range []string{"org_uuid", "account_uuid", "email_address"} {
		if v, ok := in.TokenInfo[k]; ok && v != nil && fmt.Sprint(v) != "" {
			extra[k] = v
			if k == "email_address" && email == "" {
				email = fmt.Sprint(v)
				name = email
			}
		}
	}

	return AccountPayload{
		Name:               name,
		Notes:              notes,
		Platform:           "anthropic",
		Type:               "oauth",
		Credentials:        creds,
		Extra:              extra,
		Concurrency:        concurrency,
		Priority:           1,
		RateMultiplier:     1,
		GroupIDs:           groupIDs,
		AutoPauseOnExpired: true,
	}
}

// normalizeCredentials：优先 OAuth（access_token）；否则回退 session_key（仅内部/sk 文本用）。
func normalizeCredentials(sessionKey string, tokenInfo map[string]any) map[string]any {
	if len(tokenInfo) == 0 {
		return map[string]any{"session_key": sessionKey}
	}
	if nested, ok := tokenInfo["credentials"].(map[string]any); ok && len(nested) > 0 {
		tokenInfo = nested
	}
	creds := map[string]any{}
	for k, v := range tokenInfo {
		creds[k] = v
	}
	if _, ok := creds["access_token"]; ok {
		return creds
	}
	if _, ok := creds["session_key"]; ok {
		return creds
	}
	if sessionKey != "" {
		creds["session_key"] = sessionKey
	}
	return creds
}

func WriteJSON(path string, payload any) error {
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if path == "" || path == "-" {
		_, err = os.Stdout.Write(b)
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

type APIClient struct {
	BaseURL  string
	APIKey   string
	Email    string
	Password string
	HTTP     *http.Client

	mu        sync.Mutex
	bearer    string
	bearerExp time.Time
}

func NewAPI(baseURL, apiKey string) *APIClient {
	return NewAPIWithAuth(baseURL, apiKey, "", "")
}

func NewAPIWithAuth(baseURL, apiKey, email, password string) *APIClient {
	return &APIClient{
		BaseURL:  strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		APIKey:   strings.TrimSpace(apiKey),
		Email:    strings.TrimSpace(email),
		Password: password,
		HTTP:     &http.Client{Timeout: 60 * time.Second},
	}
}

func NewAPIFromConfig(cfg Config) *APIClient {
	return NewAPIWithAuth(cfg.URL, cfg.APIKey, cfg.Email, cfg.Password)
}

func (a *APIClient) postJSON(path string, body any) (map[string]any, error) {
	headers, err := a.AuthHeaders()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, a.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json, text/plain, */*")
	}

	resp, err := a.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var parsed any
	if len(data) > 0 {
		_ = json.Unmarshal(data, &parsed)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("sub2api %s -> HTTP %d: %s", path, resp.StatusCode, string(data))
	}
	return unwrapData(parsed), nil
}

func unwrapData(v any) map[string]any {
	m, ok := v.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	if data, ok := m["data"].(map[string]any); ok {
		return data
	}
	return m
}

// CookieAuth 对齐扩展：POST /api/v1/admin/accounts/cookie-auth
func (a *APIClient) CookieAuth(sessionKey string) (map[string]any, error) {
	return a.postJSON("/api/v1/admin/accounts/cookie-auth", map[string]any{
		"session_id": "",
		"code":       sessionKey,
	})
}

// CreateAccount 对齐扩展：POST /api/v1/admin/accounts
func (a *APIClient) CreateAccount(payload AccountPayload) (map[string]any, error) {
	return a.postJSON("/api/v1/admin/accounts", payload)
}

// ExportWithOptionalAuth 优先用 cookie-auth 丰富 credentials，再组装导出体。
func ExportWithOptionalAuth(in ExportInput, api *APIClient) (AccountPayload, map[string]any, error) {
	var tokenInfo map[string]any
	if api != nil && api.CanAuth() {
		info, err := api.CookieAuth(in.SessionKey)
		if err != nil {
			return AccountPayload{}, nil, fmt.Errorf("cookie-auth 失败: %w", err)
		}
		tokenInfo = info
		in.TokenInfo = info
	}
	payload := BuildAccountPayload(in)
	return payload, tokenInfo, nil
}
