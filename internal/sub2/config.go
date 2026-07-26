package sub2

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	URL          string `json:"url"`
	APIKey       string `json:"apiKey"`
	Email        string `json:"email"`
	Password     string `json:"password"`
	Group        string `json:"group"` // 分组名称或 ID（对齐 gpt-register）
	AutoExport   bool   `json:"autoExport"`
	AutoExportSK bool   `json:"autoExportSk"` // 成功后额外导出 email----sessionKey txt
	AutoPush     bool   `json:"autoPush"`
	Concurrency  int    `json:"concurrency"`
}

type ConfigStore struct {
	path string
	Cfg  Config
}

func NewConfigStore(path string) (*ConfigStore, error) {
	s := &ConfigStore{
		path: path,
		Cfg: Config{
			Group:       "2",
			AutoExport:  true,
			AutoPush:    false,
			Concurrency: 10,
		},
	}
	if path == "" {
		return s, nil
	}
	_ = s.Load()
	if strings.TrimSpace(s.Cfg.Group) == "" {
		s.Cfg.Group = "2"
	}
	if s.Cfg.Concurrency <= 0 {
		s.Cfg.Concurrency = 10
	}
	return s, nil
}

func (s *ConfigStore) Load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	if strings.TrimSpace(cfg.Group) == "" {
		if v, ok := raw["groupId"]; ok && v != nil {
			cfg.Group = strings.TrimSpace(fmt.Sprint(v))
		}
		if v, ok := raw["group_id"]; ok && v != nil && cfg.Group == "" {
			cfg.Group = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	s.Cfg = cfg
	return nil
}

func (s *ConfigStore) Save() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.Cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, append(data, '\n'), 0o600)
}

func (s *ConfigStore) Get() Config {
	return s.Cfg
}

func (s *ConfigStore) Set(cfg Config) error {
	cfg.URL = strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.Email = strings.TrimSpace(cfg.Email)
	cfg.Password = cfg.Password // 允许含空格的密码，不 Trim 两侧以外；仅清首尾空白
	cfg.Password = strings.TrimSpace(cfg.Password)
	cfg.Group = strings.TrimSpace(cfg.Group)
	if cfg.Group == "" {
		cfg.Group = "2"
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 10
	}
	if cfg.APIKey == "" && (cfg.Email == "" || cfg.Password == "") {
		// 允许只改 url/group；鉴权在推送时再校验
	}
	s.Cfg = cfg
	return s.Save()
}

func (s *ConfigStore) Client() (*APIClient, error) {
	c := NewAPIFromConfig(s.Cfg)
	if !c.CanAuth() {
		return nil, fmt.Errorf("请配置 sub2api api_key，或管理员 email+password")
	}
	return c, nil
}

func (c Config) HasAuth() bool {
	if strings.TrimSpace(c.URL) == "" {
		return false
	}
	if strings.TrimSpace(c.APIKey) != "" {
		return true
	}
	return strings.TrimSpace(c.Email) != "" && strings.TrimSpace(c.Password) != ""
}

func (c Config) AuthMode() string {
	if strings.TrimSpace(c.APIKey) != "" {
		return "api_key"
	}
	if strings.TrimSpace(c.Email) != "" && strings.TrimSpace(c.Password) != "" {
		return "password"
	}
	return "none"
}

// PublicView 不回传完整秘钥/密码。
func (s *ConfigStore) PublicView() map[string]any {
	return map[string]any{
		"url":         s.Cfg.URL,
		"email":       s.Cfg.Email,
		"hasApiKey":   s.Cfg.APIKey != "",
		"hasPassword": s.Cfg.Password != "",
		"hasAuth":     s.Cfg.HasAuth(),
		"authMode":    s.Cfg.AuthMode(),
		"group":       s.Cfg.Group,
		"autoExport":   s.Cfg.AutoExport,
		"autoExportSk": s.Cfg.AutoExportSK,
		"autoPush":     s.Cfg.AutoPush,
		"concurrency":  s.Cfg.Concurrency,
	}
}
