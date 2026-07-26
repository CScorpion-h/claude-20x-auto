package ibanpool

import (
	"path/filepath"
	"testing"
)

func TestPickAndRecord(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(filepath.Join(dir, "iban_pool.json"))
	if err != nil {
		t.Fatal(err)
	}
	if p := s.Pick("DE"); p.Found {
		t.Fatal("empty pool should miss")
	}
	if err := s.RecordSuccess("DE90500105171234567890", "DE", "a@test.com"); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordSuccess("DE11500105179876543210", "DE", "b@test.com"); err != nil {
		t.Fatal(err)
	}
	// bump first
	_ = s.RecordSuccess("DE90500105171234567890", "DE", "c@test.com")

	p := s.Pick("DE")
	if !p.Found {
		t.Fatal("expected pick")
	}
	// lower useCount wins → second IBAN useCount=1
	if p.IBAN != "DE11500105179876543210" {
		t.Fatalf("got %s want lower-use IBAN", p.IBAN)
	}
	st := s.Stats()
	if st["count"].(int) != 2 {
		t.Fatalf("count=%v", st["count"])
	}
	if st["totalUses"].(int) != 3 {
		t.Fatalf("totalUses=%v", st["totalUses"])
	}
}
