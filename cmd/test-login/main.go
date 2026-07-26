package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/claude-20max-auto/claude-sepa/internal/claude"
	"github.com/claude-20max-auto/claude-sepa/internal/fingerprint"
	"github.com/claude-20max-auto/claude-sepa/internal/msmail"
	"github.com/claude-20max-auto/claude-sepa/internal/proxysid"
	"github.com/claude-20max-auto/claude-sepa/internal/proxyutil"
)

func main() {
	var line string
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: test-login <account-line|@file>")
		os.Exit(1)
	}
	arg := os.Args[1]
	if len(arg) > 1 && arg[0] == '@' {
		b, err := os.ReadFile(arg[1:])
		must(err)
		line = string(b)
	} else {
		line = arg
	}
	acc, err := msmail.ParseLine(line)
	must(err)

	pt, err := proxysid.NewStore(filepath.Join("data", "proxy_template.json"))
	must(err)
	proxyURL, sid, err := pt.Next()
	must(err)
	fmt.Printf("email=%s\nproxy sid=%s\n", acc.Email, sid)

	fmt.Println("== probe proxy ==")
	eg, err := proxyutil.ProbeEgress(proxyURL, 20*time.Second)
	must(err)
	fmt.Printf("exitIp=%v latency=%v\n", eg["exitIp"], eg["latencyMs"])

	fp := fingerprint.NewSession()
	fmt.Printf("fingerprint=%s chrome=%s tls=%s\n", fp.Profile.ID, fp.Profile.ChromeFull, fp.Profile.TLSProfile)

	c, err := claude.NewWithOptions(claude.Options{ProxyURL: proxyURL, Session: fp})
	must(err)
	fmt.Println("== warmup ok ==")

	fmt.Println("== ① login_methods ==")
	lm, err := c.LoginMethods(acc.Email)
	must(err)
	b, _ := json.Marshal(lm)
	fmt.Println(string(b))

	fmt.Println("== IMAP peek UID ==")
	minUID, err := msmail.PeekMailboxUID(acc.Email, acc.ClientID, acc.RefreshToken)
	must(err)
	fmt.Printf("minUID=%d\n", minUID)
	since := time.Now().UTC()

	fmt.Println("== ② send_magic_link ==")
	must(c.SendMagicLink(acc.Email, "/onboarding?"))
	fmt.Printf("pendingLogin=%q\n", c.TLS.GetCookie("pendingLogin"))

	fmt.Println("== ③ IMAP fetch magic-link/code (wait 120s) ==")
	hit, err := msmail.FetchClaudeCodeDetailed(acc.Email, acc.ClientID, acc.RefreshToken, msmail.FetchOpts{
		MinUID: minUID,
		Since:  since,
		Wait:   120 * time.Second,
	})
	must(err)
	fmt.Printf("uid=%d from=%s subj=%s nonce=%s code=%s at=%s\n",
		hit.UID, hit.From, hit.Subject, hit.Nonce, hit.Code, hit.Date.Format(time.RFC3339))

	fmt.Println("== ④ verify_magic_link ==")
	var resp *claude.VerifyMagicLinkResp
	if hit.Nonce != "" {
		resp, err = c.VerifyMagicLinkNonce(acc.Email, hit.Nonce, hit.EncodedEmail)
	} else {
		resp, err = c.VerifyMagicLink(acc.Email, hit.Code)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "VERIFY FAIL: %v\n", err)
		os.Exit(2)
	}
	fmt.Printf("success=%v sessionKeyLen=%d email=%s org=%s account=%s\n",
		resp.Success, len(c.SessionKey), c.Email, c.OrgUUID, c.AccountUUID)
	fmt.Println("OK")
}

func must(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}
}
