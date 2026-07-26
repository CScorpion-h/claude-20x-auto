package pool

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/claude-20max-auto/claude-sepa/internal/proxyutil"
	"github.com/google/uuid"
)

type Status string

const (
	StatusIdle     Status = "idle"
	StatusAssigned Status = "assigned"
	StatusUsed     Status = "used"
	StatusBad      Status = "bad"
)

type ProxyItem struct {
	ID         string    `json:"id"`
	URL        string    `json:"url"`
	Status     Status    `json:"status"`
	BoundJobID  string    `json:"boundJobId,omitempty"`
	BoundEmail string    `json:"boundEmail,omitempty"`
	ExitIP     string    `json:"exitIp,omitempty"`
	LastError  string    `json:"lastError,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type Store struct {
	mu    sync.Mutex
	path  string
	Items []*ProxyItem `json:"items"`
}

func NewStore(path string) (*Store, error) {
	s := &Store{path: path, Items: []*ProxyItem{}}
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
		s.Items = []*ProxyItem{}
	}
	return nil
}

func (s *Store) Save() error {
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

func (s *Store) List() []*ProxyItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*ProxyItem, len(s.Items))
	copy(out, s.Items)
	return out
}

func (s *Store) Stats() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := map[string]int{"total": len(s.Items), "idle": 0, "assigned": 0, "used": 0, "bad": 0}
	for _, it := range s.Items {
		m[string(it.Status)]++
	}
	return m
}

func (s *Store) AddLines(lines []string) (added int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	exist := map[string]bool{}
	for _, it := range s.Items {
		exist[it.URL] = true
	}
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		norm, e := proxyutil.Normalize(line)
		if e != nil {
			continue
		}
		if exist[norm] {
			continue
		}
		s.Items = append(s.Items, &ProxyItem{
			ID:        uuid.NewString(),
			URL:       norm,
			Status:    StatusIdle,
			CreatedAt: now,
			UpdatedAt: now,
		})
		exist[norm] = true
		added++
	}
	return added, s.saveLocked()
}

func (s *Store) ClearIdle() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.Items[:0]
	for _, it := range s.Items {
		if it.Status != StatusIdle {
			kept = append(kept, it)
		}
	}
	s.Items = kept
	return s.saveLocked()
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.Items[:0]
	for _, it := range s.Items {
		if it.ID != id {
			out = append(out, it)
		}
	}
	s.Items = out
	return s.saveLocked()
}

// Acquire 为一号注册绑定一个空闲代理（一号一 IP）。
func (s *Store) Acquire(jobID, email string) (*ProxyItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, it := range s.Items {
		if it.Status == StatusIdle {
			it.Status = StatusAssigned
			it.BoundJobID = jobID
			it.BoundEmail = email
			it.LastError = ""
			it.UpdatedAt = time.Now()
			if err := s.saveLocked(); err != nil {
				return nil, err
			}
			cp := *it
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("代理池没有 idle 代理")
}

func (s *Store) Release(id string, markBad bool, lastErr string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	it := s.findLocked(id)
	if it == nil {
		return fmt.Errorf("代理不存在")
	}
	it.BoundJobID = ""
	it.BoundEmail = ""
	it.UpdatedAt = time.Now()
	it.LastError = lastErr
	if markBad {
		it.Status = StatusBad
	} else {
		it.Status = StatusIdle
	}
	return s.saveLocked()
}

func (s *Store) MarkUsed(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	it := s.findLocked(id)
	if it == nil {
		return fmt.Errorf("代理不存在")
	}
	it.Status = StatusUsed
	it.UpdatedAt = time.Now()
	return s.saveLocked()
}

func (s *Store) SetExitIP(id, ip string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	it := s.findLocked(id)
	if it == nil {
		return fmt.Errorf("代理不存在")
	}
	it.ExitIP = ip
	it.UpdatedAt = time.Now()
	return s.saveLocked()
}

func (s *Store) SetBound(id, jobID, email string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	it := s.findLocked(id)
	if it == nil {
		return fmt.Errorf("代理不存在")
	}
	it.Status = StatusAssigned
	it.BoundJobID = jobID
	it.BoundEmail = email
	it.UpdatedAt = time.Now()
	return s.saveLocked()
}

// AcquireURL 占用指定代理 URL（须为 idle），用于手动指定代理。
func (s *Store) AcquireURL(proxyURL, jobID, email string) (*ProxyItem, error) {
	norm, err := proxyutil.Normalize(proxyURL)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var target *ProxyItem
	for _, it := range s.Items {
		if it.URL == norm {
			target = it
			break
		}
	}
	if target == nil {
		now := time.Now()
		target = &ProxyItem{
			ID:        uuid.NewString(),
			URL:       norm,
			Status:    StatusIdle,
			CreatedAt: now,
			UpdatedAt: now,
		}
		s.Items = append(s.Items, target)
	}
	if target.Status != StatusIdle {
		return nil, fmt.Errorf("代理不可用: status=%s email=%s", target.Status, target.BoundEmail)
	}
	target.Status = StatusAssigned
	target.BoundJobID = jobID
	target.BoundEmail = email
	target.LastError = ""
	target.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *target
	return &cp, nil
}

func (s *Store) Get(id string) *ProxyItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	it := s.findLocked(id)
	if it == nil {
		return nil
	}
	cp := *it
	return &cp
}

func (s *Store) ResetUsedToIdle() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, it := range s.Items {
		if it.Status == StatusUsed || it.Status == StatusBad {
			it.Status = StatusIdle
			it.BoundJobID = ""
			it.BoundEmail = ""
			it.LastError = ""
			it.UpdatedAt = time.Now()
		}
	}
	return s.saveLocked()
}

func (s *Store) findLocked(id string) *ProxyItem {
	for _, it := range s.Items {
		if it.ID == id {
			return it
		}
	}
	return nil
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
