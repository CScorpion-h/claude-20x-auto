package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/claude-20max-auto/claude-sepa/internal/claude"
	"github.com/claude-20max-auto/claude-sepa/internal/fingerprint"
	"github.com/claude-20max-auto/claude-sepa/internal/msmail"
	"github.com/claude-20max-auto/claude-sepa/internal/proxysid"
	"github.com/emersion/go-imap"
	imapclient "github.com/emersion/go-imap/client"
	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-sasl"
)

func main() {
	b, err := os.ReadFile("data/test_one_account.txt")
	must(err)
	acc, err := msmail.ParseLine(string(b))
	must(err)

	token, emailFromLink, err := latestMagicToken(acc)
	must(err)
	fmt.Printf("token=%s emailFromLink=%s\n", token, emailFromLink)

	pt, err := proxysid.NewStore(filepath.Join("data", "proxy_template.json"))
	must(err)
	proxyURL, sid, err := pt.Next()
	must(err)
	fmt.Printf("proxy sid=%s\n", sid)

	fp := fingerprint.NewSession()
	c, err := claude.NewWithOptions(claude.Options{ProxyURL: proxyURL, Session: fp})
	must(err)

	email := acc.Email
	hash := token + ":" + base64.StdEncoding.EncodeToString([]byte(email))
	fmt.Println("== warmup magic-link page ==")
	_ = c.TLS.Warmup("/magic-link#" + hash)
	c.TLS.EnsurePendingLogin()

	encEmail := base64.StdEncoding.EncodeToString([]byte(email))
	candidates := []map[string]any{
		{"credentials": map[string]any{
			"method": "nonce",
			"nonce": map[string]any{
				"nonce":                  token,
				"encoded_email_address": encEmail,
			},
		}, "locale": "en-US", "oauth_client_id": nil, "source": "claude"},
		{"credentials": map[string]any{
			"method":        "nonce",
			"email_address": email,
			"nonce": map[string]any{
				"nonce":                  token,
				"encoded_email_address": encEmail,
			},
		}, "locale": "en-US", "oauth_client_id": nil, "source": "claude"},
		{"credentials": map[string]any{
			"method": "nonce",
			"nonce": map[string]any{
				"value":                  token,
				"encoded_email_address": encEmail,
			},
		}, "locale": "en-US", "oauth_client_id": nil, "source": "claude"},
		{"credentials": map[string]any{
			"method":                 "nonce",
			"email_address":          email,
			"nonce":                  token,
			"encoded_email_address": encEmail,
		}, "locale": "en-US", "oauth_client_id": nil, "source": "claude"},
	}
	_ = hash

	for i, req := range candidates {
		raw, _ := json.Marshal(req)
		fmt.Printf("== try %d == %s\n", i+1, string(raw))
		status, body, err := c.DoJSONBytes("POST", "/api/auth/verify_magic_link", req)
		fmt.Printf("status=%d err=%v body=%s\n", status, err, truncate(body, 300))
		if err == nil && status >= 200 && status < 300 {
			fmt.Println("SUCCESS")
			return
		}
	}
	fmt.Println("all candidates failed")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func must(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}
}

var linkRe = regexp.MustCompile(`https://claude\.ai/magic-link#([0-9a-fA-F]+):([A-Za-z0-9+/=]+)`)

func latestMagicToken(acc *msmail.Account) (token, email string, err error) {
	tok, err := msmail.RefreshAccessToken(acc.ClientID, acc.RefreshToken)
	if err != nil {
		return "", "", err
	}
	c, err := imapclient.DialTLS("outlook.office365.com:993", nil)
	if err != nil {
		return "", "", err
	}
	defer c.Logout()
	if err := c.Authenticate(xo(acc.Email, tok.AccessToken)); err != nil {
		return "", "", err
	}
	mbox, err := c.Select("INBOX", true)
	if err != nil {
		return "", "", err
	}
	from := uint32(1)
	if mbox.Messages > 8 {
		from = mbox.Messages - 7
	}
	seq := new(imap.SeqSet)
	seq.AddRange(from, mbox.Messages)
	section := &imap.BodySectionName{}
	items := []imap.FetchItem{imap.FetchEnvelope, imap.FetchUid, section.FetchItem()}
	messages := make(chan *imap.Message, 16)
	done := make(chan error, 1)
	go func() { done <- c.Fetch(seq, items, messages) }()
	var bestUID uint32
	for msg := range messages {
		if msg == nil {
			continue
		}
		body := ""
		if r := msg.GetBody(section); r != nil {
			body = readBody(r)
		}
		m := linkRe.FindStringSubmatch(body)
		if m == nil {
			continue
		}
		if msg.Uid >= bestUID {
			bestUID = msg.Uid
			token = m[1]
			raw, decErr := base64.StdEncoding.DecodeString(m[2])
			if decErr != nil {
				raw, _ = base64.RawStdEncoding.DecodeString(m[2])
			}
			email = string(raw)
		}
	}
	if err := <-done; err != nil {
		return "", "", err
	}
	if token == "" {
		return "", "", fmt.Errorf("no magic-link in recent mail")
	}
	return token, email, nil
}

func readBody(r io.Reader) string {
	mr, err := mail.CreateReader(r)
	if err != nil {
		b, _ := io.ReadAll(io.LimitReader(r, 128<<10))
		return string(b)
	}
	var parts []string
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		switch p.Header.(type) {
		case *mail.InlineHeader:
			b, _ := io.ReadAll(io.LimitReader(p.Body, 128<<10))
			parts = append(parts, string(b))
		}
	}
	return strings.Join(parts, "\n")
}

type xoc struct {
	u, t string
	done bool
}

func xo(u, t string) sasl.Client { return &xoc{u: u, t: t} }
func (c *xoc) Start() (string, []byte, error) {
	c.done = true
	return "XOAUTH2", []byte(fmt.Sprintf("user=%s\x01auth=Bearer %s\x01\x01", c.u, c.t)), nil
}
func (c *xoc) Next([]byte) ([]byte, error) {
	if c.done {
		return nil, fmt.Errorf("unexpected")
	}
	return nil, nil
}
