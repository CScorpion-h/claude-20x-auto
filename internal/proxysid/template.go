package proxysid

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// 默认 1024proxy 风格：用户名内嵌 sid，每次随机 sid = 1号1IP
const DefaultTemplate = "socks5://USER-region-Rand-sid-{sid}-t-120:PASSWORD@host.example.com:3000"

type Config struct {
	Template string `json:"template"`
}

type Store struct {
	path string
	Cfg  Config
}

func NewStore(path string) (*Store, error) {
	s := &Store{path: path, Cfg: Config{Template: DefaultTemplate}}
	if path == "" {
		return s, nil
	}
	_ = s.Load()
	if strings.TrimSpace(s.Cfg.Template) == "" {
		s.Cfg.Template = DefaultTemplate
	}
	return s, nil
}

func (s *Store) Load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, &s.Cfg)
}

func (s *Store) Save() error {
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

func (s *Store) SetTemplate(tpl string) error {
	tpl = strings.TrimSpace(tpl)
	if tpl == "" {
		return fmt.Errorf("代理模板为空")
	}
	s.Cfg.Template = tpl
	return s.Save()
}

func (s *Store) GetTemplate() string {
	if strings.TrimSpace(s.Cfg.Template) == "" {
		return DefaultTemplate
	}
	return s.Cfg.Template
}

var sidRe = regexp.MustCompile(`(?i)sid-([A-Za-z0-9]+)`)

// Build 生成带新随机 SID 的代理 URL（一号一 IP）。
func Build(template string) (proxyURL string, sid string, err error) {
	template = strings.TrimSpace(template)
	if template == "" {
		template = DefaultTemplate
	}
	sid = RandomSID(8)
	out := template
	switch {
	case strings.Contains(out, "{sid}"):
		out = strings.ReplaceAll(out, "{sid}", sid)
	case sidRe.MatchString(out):
		out = sidRe.ReplaceAllString(out, "sid-"+sid)
	default:
		return "", "", fmt.Errorf("模板需包含 {sid} 或 sid-xxx 片段")
	}
	if !strings.Contains(out, "://") {
		out = "socks5://" + out
	}
	return out, sid, nil
}

func (s *Store) Next() (proxyURL, sid string, err error) {
	return Build(s.GetTemplate())
}

func RandomSID(n int) string {
	const pool = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	for i := 0; i < n; i++ {
		v, _ := rand.Int(rand.Reader, big.NewInt(int64(len(pool))))
		b[i] = pool[v.Int64()]
	}
	return string(b)
}
