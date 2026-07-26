package ibanpool

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Entry struct {
	IBAN       string    `json:"iban"`
	Country    string    `json:"country"`
	UseCount   int       `json:"useCount"`
	LastUsedAt time.Time `json:"lastUsedAt"`
	CreatedAt  time.Time `json:"createdAt"`
	LastEmail  string    `json:"lastEmail,omitempty"`
}

type Store struct {
	mu    sync.Mutex
	path  string
	Items []*Entry `json:"items"`
}

func NewStore(path string) (*Store, error) {
	s := &Store{path: path, Items: []*Entry{}}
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
		s.Items = []*Entry{}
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
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, append(data, '\n'), 0o600)
}

// PickResult 选取结果；Found=false 表示库空，调用方应现场生成。
type PickResult struct {
	IBAN     string
	Country  string
	UseCount int
	Found    bool
}

// Pick 优先 useCount 低，同票取 lastUsedAt 更早；可复用不独占。
func (s *Store) Pick(country string) PickResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	country = strings.ToUpper(strings.TrimSpace(country))
	if country == "" {
		country = "DE"
	}
	var cands []*Entry
	for _, e := range s.Items {
		if e == nil || strings.TrimSpace(e.IBAN) == "" {
			continue
		}
		ec := strings.ToUpper(strings.TrimSpace(e.Country))
		if ec == "" {
			ec = "DE"
		}
		if ec == country {
			cands = append(cands, e)
		}
	}
	if len(cands) == 0 {
		return PickResult{Found: false}
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].UseCount != cands[j].UseCount {
			return cands[i].UseCount < cands[j].UseCount
		}
		return cands[i].LastUsedAt.Before(cands[j].LastUsedAt)
	})
	e := cands[0]
	now := time.Now()
	e.LastUsedAt = now
	// 选取时先记一次 lastUsed，成功后再 RecordSuccess 加 useCount
	_ = s.saveLocked()
	return PickResult{
		IBAN:     e.IBAN,
		Country:  first(e.Country, country),
		UseCount: e.UseCount,
		Found:    true,
	}
}

// RecordSuccess 结账成功后 upsert；useCount++。
func (s *Store) RecordSuccess(iban, country, email string) error {
	iban = normalizeIBAN(iban)
	if iban == "" {
		return fmt.Errorf("iban 为空")
	}
	country = strings.ToUpper(strings.TrimSpace(country))
	if country == "" {
		country = "DE"
	}
	email = strings.TrimSpace(email)

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for _, e := range s.Items {
		if e != nil && normalizeIBAN(e.IBAN) == iban {
			e.UseCount++
			e.LastUsedAt = now
			e.Country = country
			if email != "" {
				e.LastEmail = email
			}
			return s.saveLocked()
		}
	}
	s.Items = append(s.Items, &Entry{
		IBAN:       iban,
		Country:    country,
		UseCount:   1,
		LastUsedAt: now,
		CreatedAt:  now,
		LastEmail:  email,
	})
	return s.saveLocked()
}

func (s *Store) Stats() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	totalUses := 0
	byCountry := map[string]int{}
	for _, e := range s.Items {
		if e == nil {
			continue
		}
		totalUses += e.UseCount
		c := strings.ToUpper(strings.TrimSpace(e.Country))
		if c == "" {
			c = "DE"
		}
		byCountry[c]++
	}
	return map[string]any{
		"count":      len(s.Items),
		"totalUses":  totalUses,
		"byCountry":  byCountry,
	}
}

func (s *Store) List(limit int) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]*Entry, 0, len(s.Items))
	for _, e := range s.Items {
		if e != nil {
			items = append(items, e)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].LastUsedAt.After(items[j].LastUsedAt)
	})
	if limit <= 0 || limit > len(items) {
		limit = len(items)
	}
	out := make([]Entry, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, *items[i])
	}
	return out
}

func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Items = []*Entry{}
	return s.saveLocked()
}

func normalizeIBAN(iban string) string {
	iban = strings.ToUpper(strings.TrimSpace(iban))
	return strings.ReplaceAll(iban, " ", "")
}

func first(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
