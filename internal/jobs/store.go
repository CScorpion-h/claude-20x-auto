package jobs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
)

type Phase string

const (
	PhaseCreated   Phase = "created"
	PhaseCodeSent  Phase = "code_sent"
	PhaseVerified  Phase = "verified"
	PhaseCheckout  Phase = "checkout"
	PhaseDone      Phase = "done"
	PhaseFailed    Phase = "failed"
)

type Job struct {
	ID            string         `json:"id"`
	Email         string         `json:"email"`
	ProxyID       string         `json:"proxyId"`
	ProxyURL      string         `json:"proxyUrl"`
	ExitIP        string         `json:"exitIp,omitempty"`
	Phase         Phase          `json:"phase"`
	SessionKey    string         `json:"sessionKey,omitempty"`
	OrgUUID       string         `json:"orgUuid,omitempty"`
	AccountUUID   string         `json:"accountUuid,omitempty"`
	CheckoutID    string         `json:"checkoutId,omitempty"`
	Subscription  string         `json:"subscriptionId,omitempty"`
	Entitled      bool           `json:"entitled"`
	PaymentStatus string         `json:"paymentStatus,omitempty"`
	SubStatus     string         `json:"subStatus,omitempty"`
	SubPayType    string         `json:"subPayType,omitempty"`
	Billing       map[string]any `json:"billing,omitempty"`
	Sub2JSONPath  string         `json:"sub2JsonPath,omitempty"`
	LastError     string         `json:"lastError,omitempty"`
	Logs          []string       `json:"logs"`
	CreatedAt     time.Time      `json:"createdAt"`
	UpdatedAt     time.Time      `json:"updatedAt"`
}

type Store struct {
	mu    sync.Mutex
	path  string
	Items []*Job `json:"items"`
}

func NewStore(path string) (*Store, error) {
	s := &Store{path: path, Items: []*Job{}}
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
		s.Items = []*Job{}
	}
	return nil
}

func (s *Store) List() []*Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Job, len(s.Items))
	for i, j := range s.Items {
		cp := *j
		out[i] = &cp
	}
	return out
}

func (s *Store) Get(id string) *Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.findLocked(id)
	if j == nil {
		return nil
	}
	cp := *j
	cp.Logs = append([]string{}, j.Logs...)
	return &cp
}

func (s *Store) Create(email, proxyID, proxyURL string) (*Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	j := &Job{
		ID:        uuid.NewString(),
		Email:     email,
		ProxyID:   proxyID,
		ProxyURL:  proxyURL,
		Phase:     PhaseCreated,
		Logs:      []string{},
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.Items = append([]*Job{j}, s.Items...)
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *j
	return &cp, nil
}

func (s *Store) Update(id string, fn func(j *Job)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.findLocked(id)
	if j == nil {
		return fmt.Errorf("任务不存在")
	}
	fn(j)
	j.UpdatedAt = time.Now()
	return s.saveLocked()
}

func (s *Store) Log(id, msg string) {
	_ = s.Update(id, func(j *Job) {
		line := time.Now().Format("15:04:05") + " " + msg
		j.Logs = append(j.Logs, line)
		if len(j.Logs) > 200 {
			j.Logs = j.Logs[len(j.Logs)-200:]
		}
	})
}

// Clear 清空全部任务与日志（落盘）。
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Items = []*Job{}
	return s.saveLocked()
}

func (s *Store) findLocked(id string) *Job {
	for _, j := range s.Items {
		if j.ID == id {
			return j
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
