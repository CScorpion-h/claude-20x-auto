package main

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/claude-20max-auto/claude-sepa/internal/msmail"
	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-sasl"
)

func main() {
	b, err := os.ReadFile("data/test_one_account.txt")
	if err != nil {
		panic(err)
	}
	acc, err := msmail.ParseLine(string(b))
	if err != nil {
		panic(err)
	}
	tok, err := msmail.RefreshAccessToken(acc.ClientID, acc.RefreshToken)
	if err != nil {
		panic(err)
	}
	c, err := client.DialTLS("outlook.office365.com:993", nil)
	if err != nil {
		panic(err)
	}
	defer c.Logout()
	if err := c.Authenticate(xoauth2(acc.Email, tok.AccessToken)); err != nil {
		panic(err)
	}
	mbox, err := c.Select("INBOX", true)
	if err != nil {
		panic(err)
	}
	fmt.Printf("messages=%d uidNext=%d\n", mbox.Messages, mbox.UidNext)

	// last 5 UIDs
	from := uint32(1)
	if mbox.Messages > 5 {
		from = mbox.Messages - 4
	}
	seq := new(imap.SeqSet)
	seq.AddRange(from, mbox.Messages)
	section := &imap.BodySectionName{}
	items := []imap.FetchItem{imap.FetchEnvelope, imap.FetchInternalDate, imap.FetchUid, section.FetchItem()}
	messages := make(chan *imap.Message, 16)
	done := make(chan error, 1)
	go func() { done <- c.Fetch(seq, items, messages) }()

	codeRe := regexp.MustCompile(`\b(\d{6})\b`)
	linkRe := regexp.MustCompile(`https://claude\.ai/[^\s"'<>]+`)

	for msg := range messages {
		if msg == nil || msg.Envelope == nil {
			continue
		}
		fromAddr := ""
		if len(msg.Envelope.From) > 0 {
			fromAddr = msg.Envelope.From[0].Address()
		}
		body := ""
		if r := msg.GetBody(section); r != nil {
			body = readBody(r)
		}
		fmt.Println("========")
		fmt.Printf("uid=%d date=%s from=%s\nsubj=%s\n", msg.Uid, msg.InternalDate.UTC(), fromAddr, msg.Envelope.Subject)
		fmt.Printf("codes=%v\n", codeRe.FindAllString(body+" "+msg.Envelope.Subject, -1))
		fmt.Printf("links=%v\n", linkRe.FindAllString(body, -1))
		for _, m := range codeRe.FindAllStringIndex(body, -1) {
			a, b := m[0], m[1]
			if a > 80 {
				a -= 80
			} else {
				a = 0
			}
			if b+80 < len(body) {
				b += 80
			} else {
				b = len(body)
			}
			snip := body[a:b]
			snip = strings.ReplaceAll(snip, "\n", " ")
			fmt.Printf("code-ctx: ...%s...\n", snip)
		}
		// strip tags for readable plain
		plain := regexp.MustCompile(`(?s)<style.*?</style>`).ReplaceAllString(body, "")
		plain = regexp.MustCompile(`<[^>]+>`).ReplaceAllString(plain, " ")
		plain = regexp.MustCompile(`\s+`).ReplaceAllString(plain, " ")
		plain = strings.TrimSpace(plain)
		if len(plain) > 1500 {
			plain = plain[:1500]
		}
		fmt.Println("--- plain ---")
		fmt.Println(plain)
	}
	if err := <-done; err != nil {
		panic(err)
	}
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

type xo struct {
	u, t string
	done bool
}

func xoauth2(user, token string) sasl.Client { return &xo{u: user, t: token} }
func (c *xo) Start() (string, []byte, error) {
	c.done = true
	return "XOAUTH2", []byte(fmt.Sprintf("user=%s\x01auth=Bearer %s\x01\x01", c.u, c.t)), nil
}
func (c *xo) Next([]byte) ([]byte, error) {
	if c.done {
		return nil, fmt.Errorf("unexpected challenge")
	}
	return nil, nil
}
