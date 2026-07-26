package sub2

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const tokenRefreshSkew = 5 * time.Minute

// AuthHeaders 对齐 gpt-register：
// 1) 有 api_key → x-api-key
// 2) 否则用管理员 email+password 登录拿 Bearer JWT（带缓存）
func (a *APIClient) AuthHeaders() (map[string]string, error) {
	if a == nil || a.BaseURL == "" {
		return nil, fmt.Errorf("需要 sub2api 地址")
	}
	if key := strings.TrimSpace(a.APIKey); key != "" {
		return map[string]string{
			"x-api-key": key,
			"Accept":    "application/json",
		}, nil
	}
	email := strings.TrimSpace(a.Email)
	password := strings.TrimSpace(a.Password)
	if email == "" || password == "" {
		return nil, fmt.Errorf("sub2api 需要 api_key，或管理员 email+password")
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.bearer != "" && time.Now().Before(a.bearerExp) {
		return map[string]string{
			"Authorization": "Bearer " + a.bearer,
			"Accept":        "application/json",
		}, nil
	}
	token, exp, err := a.loginLocked(email, password)
	if err != nil {
		return nil, err
	}
	a.bearer = token
	a.bearerExp = exp
	return map[string]string{
		"Authorization": "Bearer " + token,
		"Accept":        "application/json",
	}, nil
}

func (a *APIClient) loginLocked(email, password string) (string, time.Time, error) {
	raw, err := json.Marshal(map[string]string{
		"email":    email,
		"password": password,
	})
	if err != nil {
		return "", time.Time{}, err
	}
	req, err := http.NewRequest(http.MethodPost, a.BaseURL+"/api/v1/auth/login", bytes.NewReader(raw))
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.HTTP.Do(req)
	if err != nil {
		return "", time.Time{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", time.Time{}, err
	}
	if resp.StatusCode >= 400 {
		return "", time.Time{}, fmt.Errorf("sub2api login failed: HTTP %d %s", resp.StatusCode, truncate(string(data), 200))
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", time.Time{}, fmt.Errorf("sub2api login payload is invalid")
	}
	body := unwrapData(parsed)
	token := strings.TrimSpace(fmt.Sprint(firstAny(body["access_token"], "")))
	if token == "" || token == "<nil>" {
		return "", time.Time{}, fmt.Errorf("sub2api login did not return access_token")
	}
	expiresIn := 3600
	if v, ok := body["expires_in"]; ok {
		switch n := v.(type) {
		case float64:
			if int(n) > 0 {
				expiresIn = int(n)
			}
		case int:
			if n > 0 {
				expiresIn = n
			}
		default:
			if n, err := strconv.Atoi(fmt.Sprint(v)); err == nil && n > 0 {
				expiresIn = n
			}
		}
	}
	if expiresIn < 60 {
		expiresIn = 60
	}
	exp := time.Now().Add(time.Duration(expiresIn)*time.Second - tokenRefreshSkew)
	return token, exp, nil
}

func (a *APIClient) CanAuth() bool {
	if a == nil || strings.TrimSpace(a.BaseURL) == "" {
		return false
	}
	if strings.TrimSpace(a.APIKey) != "" {
		return true
	}
	return strings.TrimSpace(a.Email) != "" && strings.TrimSpace(a.Password) != ""
}

func (a *APIClient) ClearTokenCache() {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.bearer = ""
	a.bearerExp = time.Time{}
	a.mu.Unlock()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
