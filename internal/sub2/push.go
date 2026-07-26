package sub2

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/claude-20max-auto/claude-sepa/internal/claudeoauth"
)

type PushResult struct {
	Payload       AccountPayload `json:"payload"`
	ExportPath    string         `json:"exportPath,omitempty"`
	SKTxtPath     string         `json:"skTxtPath,omitempty"`
	Uploaded      bool           `json:"uploaded"`
	AccountID     string         `json:"accountId,omitempty"`
	AccountName   string         `json:"accountName,omitempty"`
	ResolvedGroup int            `json:"resolvedGroup,omitempty"`
	AuthURL       string         `json:"authUrl,omitempty"`
}

// ExportAndPush：
// - OAuth：对齐 sub2api generate-auth-url → authorize → token（sessionKey 自动完成）
// - 导出 JSON：{exported_at,proxies,accounts}，credentials 为 oat/ort
// - 可选导出 email----sessionKey 的 txt
// - 推送：POST /accounts（已是 OAuth credentials）
func ExportAndPush(in ExportInput, cfg Config, exportDir string, doPush bool) (*PushResult, error) {
	if in.SessionKey == "" {
		return nil, fmt.Errorf("缺少 sessionKey")
	}
	if in.Concurrency <= 0 {
		in.Concurrency = cfg.Concurrency
	}

	var api *APIClient
	if cfg.URL != "" {
		api = NewAPIFromConfig(cfg)
		if !api.CanAuth() {
			api = nil
		}
	}
	if doPush && api == nil {
		return nil, fmt.Errorf("推送需要配置 sub2api：api_key，或管理员 email+password")
	}

	// group_ids：写进批次 JSON / 推送体，供 sub2api 归组；与 OAuth 换票无关。
	// 仅推送时向 sub2api 解析名称→ID；纯导出用本地数字即可，避免多余请求与误导日志。
	if len(in.GroupIDs) == 0 {
		groupRef := strings.TrimSpace(cfg.Group)
		if groupRef != "" {
			if doPush && api != nil {
				gid, err := api.ResolveGroupID(groupRef)
				if err != nil {
					return nil, err
				}
				if gid > 0 {
					in.GroupIDs = []int{gid}
				}
			} else if n := ParseGroupAsInt(groupRef); n > 0 {
				in.GroupIDs = []int{n}
			} else {
				in.GroupIDs = []int{2}
			}
		}
	}

	out := &PushResult{}
	baseName := sanitizeFile(in.Email)
	if baseName == "" {
		baseName = "claude"
	}
	stamp := time.Now().Format("20060102_150405")
	needOAuth := in.ExportJSON || doPush || in.OAuthOnly

	// 仅导出 sk 文本：不换票
	if in.ExportSKTxt && exportDir != "" {
		if err := os.MkdirAll(exportDir, 0o755); err != nil {
			return nil, err
		}
		email := strings.TrimSpace(in.Email)
		if email == "" {
			email = "unknown"
		}
		line := email + "----" + strings.TrimSpace(in.SessionKey) + "\n"
		path := filepath.Join(exportDir, fmt.Sprintf("%s_sk_%s.txt", baseName, stamp))
		if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
			return nil, err
		}
		out.SKTxtPath = path
	}
	if !needOAuth {
		return out, nil
	}

	// OAuth：generate-auth-url 同款 PKCE → sessionKey 完成 authorize → token
	if !hasAccessToken(in.TokenInfo) {
		info, sess, err := claudeoauth.ExchangeSessionKey(in.SessionKey, in.ProxyURL, in.OrgUUID)
		if err != nil {
			if api != nil {
				remote, err2 := api.CookieAuth(in.SessionKey)
				if err2 != nil {
					return out, fmt.Errorf("OAuth 换票失败（本地: %v；sub2api cookie-auth: %w）", err, err2)
				}
				in.TokenInfo = remote
			} else {
				return out, fmt.Errorf("OAuth 换票失败: %w", err)
			}
		} else {
			in.TokenInfo = info.AsMap()
			if sess != nil {
				out.AuthURL = sess.AuthURL
			}
			if in.Email == "" && info.EmailAddress != "" {
				in.Email = info.EmailAddress
			}
			if in.OrgUUID == "" && info.OrgUUID != "" {
				in.OrgUUID = info.OrgUUID
			}
			if in.AccountUUID == "" && info.AccountUUID != "" {
				in.AccountUUID = info.AccountUUID
			}
		}
	}

	payload := BuildAccountPayload(in)
	if !hasAccessToken(payload.Credentials) {
		return out, fmt.Errorf("credentials 缺少 access_token（sub2api oauth 测试需要 oat）")
	}
	out.Payload = payload
	if len(payload.GroupIDs) > 0 {
		out.ResolvedGroup = payload.GroupIDs[0]
	}

	if exportDir != "" && in.ExportJSON {
		if err := os.MkdirAll(exportDir, 0o755); err != nil {
			return out, err
		}
		name := sanitizeFile(in.Email)
		if name == "" {
			name = baseName
		}
		path := filepath.Join(exportDir, fmt.Sprintf("%s_%s.json", name, stamp))
		if err := WriteJSON(path, BuildBatchFile(payload)); err != nil {
			return out, err
		}
		out.ExportPath = path
	}

	if doPush {
		created, err := api.CreateAccount(payload)
		if err != nil {
			return out, fmt.Errorf("推送 sub2api 失败: %w", err)
		}
		out.Uploaded = true
		out.AccountID = fmt.Sprint(firstAny(created["id"], created["ID"], ""))
		if n, ok := created["name"].(string); ok {
			out.AccountName = n
		}
	}
	return out, nil
}

func hasAccessToken(m map[string]any) bool {
	if m == nil {
		return false
	}
	v, ok := m["access_token"]
	return ok && v != nil && strings.TrimSpace(fmt.Sprint(v)) != ""
}

func sanitizeFile(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			out = append(out, r)
		case r == '@' || r == '.' || r == '_' || r == '-':
			out = append(out, '_')
		}
	}
	return string(out)
}

func firstAny(vals ...any) any {
	for _, v := range vals {
		if v == nil {
			continue
		}
		s := fmt.Sprint(v)
		if s != "" && s != "<nil>" {
			return v
		}
	}
	return ""
}
