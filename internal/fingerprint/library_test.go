package fingerprint

import (
	"strings"
	"testing"
)

func TestNewSessionUniqueAndConsistent(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 80; i++ {
		s := NewSession()
		p := s.Profile
		if p.ChromeMajor < 120 || p.UserAgent == "" || p.SecChUA == "" {
			t.Fatalf("invalid profile: %+v", p)
		}
		if !strings.Contains(p.UserAgent, "Chrome/") {
			t.Fatalf("ua missing Chrome: %s", p.UserAgent)
		}
		if !strings.Contains(p.SecChUA, "Chromium") || !strings.Contains(p.SecChUA, "Google Chrome") {
			t.Fatalf("sec-ch-ua incomplete: %s", p.SecChUA)
		}
		if p.ClientPlatform != DefaultClientPlatform {
			t.Fatalf("client platform: %s", p.ClientPlatform)
		}
		key := s.DeviceID + "|" + s.AnonymousID + "|" + s.ActivitySessionID
		if seen[key] {
			t.Fatalf("duplicate session ids")
		}
		seen[key] = true
	}
	if LibrarySize() < 100 {
		t.Fatalf("library space too small: %d", LibrarySize())
	}
}
