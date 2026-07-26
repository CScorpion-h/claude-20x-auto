package claudeoauth

import (
	"strings"
	"testing"
)

func TestGenerateAuthURL(t *testing.T) {
	sess, err := GenerateAuthURL(true)
	if err != nil {
		t.Fatal(err)
	}
	if sess.AuthURL == "" || sess.CodeVerifier == "" || sess.State == "" {
		t.Fatalf("%#v", sess)
	}
	if !strings.Contains(sess.AuthURL, "claude.ai/oauth/authorize") {
		t.Fatalf("url=%s", sess.AuthURL)
	}
	if !strings.Contains(sess.AuthURL, "code_challenge_method=S256") {
		t.Fatalf("url=%s", sess.AuthURL)
	}
	if !strings.Contains(sess.AuthURL, ClientID) {
		t.Fatalf("missing client_id")
	}
	if sess.Scope != ScopeOAuth {
		t.Fatalf("scope=%s", sess.Scope)
	}
}
