package msmail

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type TokenResult struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	TokenType    string `json:"token_type"`
	Scope        string `json:"scope"`
}

// RefreshAccessToken 用 refresh_token 换 IMAP access_token（consumers）。
func RefreshAccessToken(clientID, refreshToken string) (*TokenResult, error) {
	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("scope", "https://outlook.office.com/IMAP.AccessAsUser.All offline_access")

	endpoints := []string{
		"https://login.microsoftonline.com/consumers/oauth2/v2.0/token",
		"https://login.microsoftonline.com/common/oauth2/v2.0/token",
	}
	var lastErr error
	client := &http.Client{Timeout: 30 * time.Second}
	for _, ep := range endpoints {
		req, err := http.NewRequest(http.MethodPost, ep, strings.NewReader(form.Encode()))
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode >= 400 {
			lastErr = fmt.Errorf("token HTTP %d: %s", resp.StatusCode, truncate(string(body), 300))
			continue
		}
		var out TokenResult
		if err := json.Unmarshal(body, &out); err != nil {
			lastErr = err
			continue
		}
		if out.AccessToken == "" {
			lastErr = fmt.Errorf("无 access_token: %s", truncate(string(body), 300))
			continue
		}
		return &out, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("刷新 token 失败")
	}
	return nil, lastErr
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
