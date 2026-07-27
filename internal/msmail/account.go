package msmail

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type Status string

const (
	StatusIdle     Status = "idle"
	StatusRunning  Status = "running"
	StatusDone     Status = "done"
	StatusFailed   Status = "failed"
	StatusDisabled Status = "disabled"
)

// Account 微软账号池条目：email----password----clientId----refreshToken
type Account struct {
	ID           string    `json:"id"`
	Email        string    `json:"email"`
	Password     string    `json:"password"`
	ClientID     string    `json:"clientId"`
	RefreshToken string    `json:"refreshToken"`
	Status       Status    `json:"status"`
	BoundJobID   string    `json:"boundJobId,omitempty"`
	LastError    string    `json:"lastError,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type Store struct {
	mu    sync.Mutex
	path  string
	Items []*Account `json:"items"`
}

func NewStore(path string) (*Store, error) {
	s := &Store{path: path, Items: []*Account{}}
	if path == "" {
		return s, nil
	}
	if err := s.Load(); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	var tmp Store
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	s.Items = tmp.Items
	if s.Items == nil {
		s.Items = []*Account{}
	}
	return nil
}

func (s *Store) List() []*Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Account, len(s.Items))
	for i, a := range s.Items {
		cp := *a
		out[i] = &cp
	}
	return out
}

func (s *Store) Stats() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := map[string]int{"total": len(s.Items), "idle": 0, "running": 0, "done": 0, "failed": 0, "disabled": 0}
	for _, a := range s.Items {
		m[string(a.Status)]++
	}
	return m
}

func (s *Store) Get(id string) *Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.Items {
		if a.ID == id {
			cp := *a
			return &cp
		}
	}
	return nil
}

// ParseLine 解析 email----password----clientId----refreshToken
func ParseLine(line string) (*Account, error) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return nil, fmt.Errorf("空行")
	}
	parts := strings.Split(line, "----")
	if len(parts) < 4 {
		return nil, fmt.Errorf("格式应为 email----password----clientId----refreshToken")
	}
	email := strings.TrimSpace(parts[0])
	pass := strings.TrimSpace(parts[1])
	clientID := strings.TrimSpace(parts[2])
	token := strings.TrimSpace(strings.Join(parts[3:], "----"))
	if email == "" || clientID == "" || token == "" {
		return nil, fmt.Errorf("邮箱/clientId/refreshToken 不能为空")
	}
	now := time.Now()
	return &Account{
		ID:           uuid.NewString(),
		Email:        strings.ToLower(email),
		Password:     pass,
		ClientID:     clientID,
		RefreshToken: token,
		Status:       StatusIdle,
		CreatedAt:    now,
		UpdatedAt:    now,
	}, nil
}

// EmailsFromLines 按文本框顺序解析邮箱（去重）；无效行忽略。
func EmailsFromLines(lines []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, line := range lines {
		acc, e := ParseLine(line)
		if e != nil {
			continue
		}
		em := strings.ToLower(strings.TrimSpace(acc.Email))
		if em == "" || seen[em] {
			continue
		}
		seen[em] = true
		out = append(out, em)
	}
	return out
}

func (s *Store) ImportLines(lines []string) (added int, updated int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	byEmail := map[string]*Account{}
	for _, a := range s.Items {
		byEmail[strings.ToLower(a.Email)] = a
	}
	for _, line := range lines {
		acc, e := ParseLine(line)
		if e != nil {
			continue
		}
		if old := byEmail[acc.Email]; old != nil {
			// 重复导入：更新凭证并把状态重置为 idle，便于重跑
			old.Password = acc.Password
			old.ClientID = acc.ClientID
			old.RefreshToken = acc.RefreshToken
			old.Status = StatusIdle
			old.LastError = ""
			old.BoundJobID = ""
			old.UpdatedAt = time.Now()
			updated++
			continue
		}
		s.Items = append(s.Items, acc)
		byEmail[acc.Email] = acc
		added++
	}
	return added, updated, s.saveLocked()
}

// AcquireByEmails 只占用文本框指定的账号（按给定顺序），不会误跑池里其它旧号。
func (s *Store) AcquireByEmails(emails []string) ([]*Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(emails) == 0 {
		return nil, fmt.Errorf("未指定要跑的账号")
	}
	byEmail := map[string]*Account{}
	for _, a := range s.Items {
		byEmail[strings.ToLower(a.Email)] = a
	}
	var out []*Account
	var missing []string
	now := time.Now()
	for _, raw := range emails {
		em := strings.ToLower(strings.TrimSpace(raw))
		if em == "" {
			continue
		}
		a := byEmail[em]
		if a == nil {
			missing = append(missing, em)
			continue
		}
		if a.Status == StatusRunning {
			return nil, fmt.Errorf("账号正在运行中: %s", em)
		}
		a.Status = StatusRunning
		a.LastError = ""
		a.BoundJobID = ""
		a.UpdatedAt = now
		cp := *a
		out = append(out, &cp)
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("账号池中不存在: %s", strings.Join(missing, ", "))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("没有可运行的账号")
	}
	return out, s.saveLocked()
}

// FailedEmails 返回当前 failed 账号邮箱（池内顺序）。
func (s *Store) FailedEmails() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, a := range s.Items {
		if a != nil && a.Status == StatusFailed {
			out = append(out, a.Email)
		}
	}
	return out
}

// ResetForRerun 仅把 failed 重置为 idle，便于失败重试。
// done 保持 done，不会自动打回 idle（要重跑请重新粘贴该账号再导入）。
func (s *Store) ResetForRerun() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, a := range s.Items {
		if a.Status == StatusFailed {
			a.Status = StatusIdle
			a.LastError = ""
			a.BoundJobID = ""
			a.UpdatedAt = time.Now()
			n++
		}
	}
	return n, s.saveLocked()
}

func (s *Store) AcquireIdle(n int) ([]*Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n <= 0 {
		n = 1
	}
	var out []*Account
	for _, a := range s.Items {
		if a.Status != StatusIdle {
			continue
		}
		a.Status = StatusRunning
		a.UpdatedAt = time.Now()
		cp := *a
		out = append(out, &cp)
		if len(out) >= n {
			break
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("账号池没有 idle 账号")
	}
	return out, s.saveLocked()
}

func (s *Store) BindJob(id, jobID string) error {
	return s.update(id, func(a *Account) {
		a.BoundJobID = jobID
		a.Status = StatusRunning
	})
}

func (s *Store) Mark(id string, st Status, lastErr string) error {
	return s.update(id, func(a *Account) {
		a.Status = st
		a.LastError = lastErr
		if st == StatusIdle {
			a.BoundJobID = ""
		}
	})
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.Items[:0]
	for _, a := range s.Items {
		if a.ID != id {
			out = append(out, a)
		}
	}
	s.Items = out
	return s.saveLocked()
}

func (s *Store) ClearDone() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.Items[:0]
	for _, a := range s.Items {
		if a.Status != StatusDone && a.Status != StatusFailed {
			out = append(out, a)
		}
	}
	s.Items = out
	return s.saveLocked()
}

// ClearAll 清空整个账号池。
func (s *Store) ClearAll() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Items = []*Account{}
	return s.saveLocked()
}

func (s *Store) update(id string, fn func(*Account)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.Items {
		if a.ID == id {
			fn(a)
			a.UpdatedAt = time.Now()
			return s.saveLocked()
		}
	}
	return fmt.Errorf("账号不存在")
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(map[string]any{"items": s.Items}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, append(data, '\n'), 0o600)
}
