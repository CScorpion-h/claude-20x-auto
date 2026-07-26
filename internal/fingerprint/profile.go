package fingerprint

import (
	"fmt"
	"math/rand"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Profile 浏览器指纹：UA / Client Hints / Anthropic 客户端标识 / TLS 档位需自洽。
type Profile struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	UserAgent       string `json:"userAgent"`
	SecChUA         string `json:"secChUa"`
	SecChUAMobile   string `json:"secChUaMobile"`
	SecChUAPlatform string `json:"secChUaPlatform"`
	AcceptLanguage  string `json:"acceptLanguage"`
	Platform        string `json:"platform"` // Windows / macOS
	OSVersion       string `json:"osVersion,omitempty"`
	ChromeMajor     int    `json:"chromeMajor"`
	ChromeFull      string `json:"chromeFull"`
	ClientSHA       string `json:"clientSha"`
	ClientBuild     string `json:"clientBuild"`
	ClientVersion   string `json:"clientVersion"`
	ClientPlatform  string `json:"clientPlatform"`
	TLSProfile      string `json:"tlsProfile"`
}

// Session 单账号绑定的运行时指纹（一号一指纹）。
type Session struct {
	Profile           Profile
	DeviceID          string
	AnonymousID       string
	ActivitySessionID string
	CreatedAt         time.Time
}

const (
	DefaultClientSHA      = "20d9aa474237b1cc7f12faa3471d142703130109"
	DefaultClientBuild    = "1784947364"
	DefaultClientVersion  = "1.0.0"
	DefaultClientPlatform = "web_claude_ai"
)

var (
	mu  sync.Mutex
	rng = rand.New(rand.NewSource(time.Now().UnixNano()))
)

func Library() []Profile {
	mu.Lock()
	defer mu.Unlock()
	// 物化一批样例供 UI 查看（非全组合爆炸）
	out := make([]Profile, 0, 48)
	for i := 0; i < 48; i++ {
		out = append(out, buildRandomProfileLocked())
	}
	return out
}

func LibrarySize() int {
	// 估算可组合空间：版本 × OS × 语言 × brand 变体
	return len(chromeMajors) * len(osPresets) * len(locales) * len(greaseBrands)
}

func Pick() Profile {
	mu.Lock()
	defer mu.Unlock()
	return buildRandomProfileLocked()
}

// NewSession 为单个账号创建独立指纹：组合随机 + 运行时 ID 唯一。
func NewSession() *Session {
	mu.Lock()
	p := buildRandomProfileLocked()
	mu.Unlock()
	return &Session{
		Profile:           p,
		DeviceID:          uuid.NewString(),
		AnonymousID:       fmt.Sprintf("claudeai.v1.%s", uuid.NewString()),
		ActivitySessionID: uuid.NewString(),
		CreatedAt:         time.Now(),
	}
}

func (s *Session) AjsAnonymousID() string {
	if s == nil {
		return ""
	}
	return s.AnonymousID
}
