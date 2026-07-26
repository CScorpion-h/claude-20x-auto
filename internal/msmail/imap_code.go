package msmail

import (
	"fmt"
	"io"
	"mime/quotedprintable"
	"regexp"
	"strings"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-message/mail"
)

var (
	codeRe = regexp.MustCompile(`\b(\d{6})\b`)
	// 邮件里的登录链：https://claude.ai/magic-link#<nonce>:<base64email>
	magicLinkRe = regexp.MustCompile(`https://claude\.ai/magic-link#([0-9a-fA-F]{16,64}):([A-Za-z0-9+/=]+)`)
	cssHexRe    = regexp.MustCompile(`(?i)#([0-9a-f]{6})\b`)
	qpSoftBreak = regexp.MustCompile(`=\r?\n`)
)

type FetchOpts struct {
	// MinUID 发码前邮箱的 UIDNEXT-1 / 最高 UID；只接受更大的 UID（比时间过滤可靠）
	MinUID       uint32
	Since        time.Time // 辅助：InternalDate 下限（UTC）
	Wait         time.Duration
	ExcludeCodes map[string]bool
}

type CodeHit struct {
	Code          string // 6 位数字码（部分账号邮件会带；CSS #hex 已过滤）
	Nonce         string // magic-link hash 中的 nonce（当前 Outlook 邮件主路径）
	EncodedEmail  string // magic-link 里的 base64 邮箱
	UID           uint32
	Subject       string
	From          string
	Date          time.Time
}

func (h *CodeHit) HasLoginMaterial() bool {
	return h != nil && (h.Nonce != "" || h.Code != "")
}

// PeekMailboxUID 连接 IMAP，返回当前最高 UID（用于发码前打水位）。
func PeekMailboxUID(email, clientID, refreshToken string) (uint32, error) {
	tok, err := RefreshAccessToken(clientID, refreshToken)
	if err != nil {
		return 0, fmt.Errorf("刷新 OAuth: %w", err)
	}
	c, err := client.DialTLS("outlook.office365.com:993", nil)
	if err != nil {
		return 0, err
	}
	defer c.Logout()
	if err := c.Authenticate(newXOAuth2Client(email, tok.AccessToken)); err != nil {
		return 0, fmt.Errorf("IMAP XOAUTH2 失败: %w", err)
	}
	mbox, err := c.Select("INBOX", true)
	if err != nil {
		return 0, err
	}
	if mbox.Messages == 0 {
		return 0, nil
	}
	return mbox.UidNext - 1, nil
}

func FetchClaudeCode(email, clientID, refreshToken string, since time.Time, wait time.Duration) (string, error) {
	hit, err := FetchClaudeCodeDetailed(email, clientID, refreshToken, FetchOpts{Since: since, Wait: wait})
	if err != nil {
		return "", err
	}
	return hit.Code, nil
}

func FetchClaudeCodeOpts(email, clientID, refreshToken string, opt FetchOpts) (string, error) {
	hit, err := FetchClaudeCodeDetailed(email, clientID, refreshToken, opt)
	if err != nil {
		return "", err
	}
	return hit.Code, nil
}

func FetchClaudeCodeDetailed(email, clientID, refreshToken string, opt FetchOpts) (*CodeHit, error) {
	tok, err := RefreshAccessToken(clientID, refreshToken)
	if err != nil {
		return nil, fmt.Errorf("刷新 OAuth: %w", err)
	}
	wait := opt.Wait
	if wait <= 0 {
		wait = 90 * time.Second
	}
	deadline := time.Now().Add(wait)
	exclude := opt.ExcludeCodes
	if exclude == nil {
		exclude = map[string]bool{}
	}
	sinceUTC := opt.Since.UTC()
	if sinceUTC.IsZero() {
		sinceUTC = time.Now().UTC().Add(-2 * time.Minute)
	}

	// fallback_code_configuration.show_input_after_delay ≈ 5s
	time.Sleep(5 * time.Second)

	var lastErr error
	for time.Now().Before(deadline) {
		hit, err := fetchOnce(email, tok.AccessToken, opt.MinUID, sinceUTC, exclude)
		if err != nil {
			lastErr = err
		} else if hit != nil && hit.HasLoginMaterial() {
			return hit, nil
		}
		time.Sleep(4 * time.Second)
	}
	if lastErr != nil {
		return nil, fmt.Errorf("未取到验证码: %w", lastErr)
	}
	return nil, fmt.Errorf("超时未取到 UID>%d 的新 Claude 验证码", opt.MinUID)
}

func fetchOnce(email, accessToken string, minUID uint32, sinceUTC time.Time, exclude map[string]bool) (*CodeHit, error) {
	c, err := client.DialTLS("outlook.office365.com:993", nil)
	if err != nil {
		return nil, err
	}
	defer c.Logout()
	if err := c.Authenticate(newXOAuth2Client(email, accessToken)); err != nil {
		return nil, fmt.Errorf("IMAP XOAUTH2 失败: %w", err)
	}
	mbox, err := c.Select("INBOX", false)
	if err != nil {
		return nil, err
	}
	if mbox.Messages == 0 {
		return nil, nil
	}

	var seq *imap.SeqSet
	if minUID > 0 {
		// UID SEARCH UID (minUID+1):*
		criteria := imap.NewSearchCriteria()
		uidSet := new(imap.SeqSet)
		uidSet.AddRange(minUID+1, 0) // 0 = * in go-imap range
		criteria.Uid = uidSet
		uids, err := c.UidSearch(criteria)
		if err != nil {
			return nil, err
		}
		if len(uids) == 0 {
			return nil, nil
		}
		seq = new(imap.SeqSet)
		seq.AddNum(uids...)
		return scanUID(c, seq, minUID, sinceUTC, exclude)
	}

	// 无 UID 水位时退化为最近 20 封 + 时间过滤
	from := uint32(1)
	if mbox.Messages > 20 {
		from = mbox.Messages - 19
	}
	seq = new(imap.SeqSet)
	seq.AddRange(from, mbox.Messages)
	return scanSeq(c, seq, sinceUTC, exclude)
}

func scanUID(c *client.Client, uidSet *imap.SeqSet, minUID uint32, sinceUTC time.Time, exclude map[string]bool) (*CodeHit, error) {
	section := &imap.BodySectionName{}
	items := []imap.FetchItem{imap.FetchEnvelope, imap.FetchInternalDate, imap.FetchUid, section.FetchItem()}
	messages := make(chan *imap.Message, 32)
	done := make(chan error, 1)
	go func() {
		done <- c.UidFetch(uidSet, items, messages)
	}()
	return collectBest(messages, done, section, minUID, sinceUTC, exclude, true)
}

func scanSeq(c *client.Client, seq *imap.SeqSet, sinceUTC time.Time, exclude map[string]bool) (*CodeHit, error) {
	section := &imap.BodySectionName{}
	items := []imap.FetchItem{imap.FetchEnvelope, imap.FetchInternalDate, imap.FetchUid, section.FetchItem()}
	messages := make(chan *imap.Message, 32)
	done := make(chan error, 1)
	go func() {
		done <- c.Fetch(seq, items, messages)
	}()
	return collectBest(messages, done, section, 0, sinceUTC, exclude, false)
}

func collectBest(messages <-chan *imap.Message, done <-chan error, section *imap.BodySectionName, minUID uint32, sinceUTC time.Time, exclude map[string]bool, requireUID bool) (*CodeHit, error) {
	var best *CodeHit
	minTime := sinceUTC.Add(-30 * time.Second)

	for msg := range messages {
		if msg == nil || msg.Envelope == nil {
			continue
		}
		uid := msg.Uid
		if requireUID && uid <= minUID {
			continue
		}
		t := msg.InternalDate.UTC()
		if !requireUID && (t.IsZero() || t.Before(minTime)) {
			continue
		}
		subj := msg.Envelope.Subject
		from := ""
		if len(msg.Envelope.From) > 0 {
			from = msg.Envelope.From[0].Address()
		}
		body := ""
		if r := msg.GetBody(section); r != nil {
			body = readMailBody(r)
		}
		if !isClaudeMail(subj, from, body) {
			continue
		}
		nonce, encEmail := extractMagicLink(body)
		code := extractCode(subj + "\n" + body)
		if nonce == "" && (code == "" || exclude[code]) {
			continue
		}
		if code != "" && exclude[code] && nonce == "" {
			continue
		}
		if best == nil || uid > best.UID || (uid == 0 && t.After(best.Date)) {
			best = &CodeHit{
				Code:         code,
				Nonce:        nonce,
				EncodedEmail: encEmail,
				UID:          uid,
				Subject:      subj,
				From:         from,
				Date:         t,
			}
		}
	}
	if err := <-done; err != nil {
		return nil, err
	}
	return best, nil
}

func isClaudeMail(subj, from, body string) bool {
	s := strings.ToLower(subj + " " + from + " " + body)
	if strings.Contains(from, "anthropic.com") || strings.Contains(from, "claude.ai") {
		return true
	}
	if strings.Contains(s, "magic-link") || strings.Contains(s, "secure link to") {
		return true
	}
	return strings.Contains(s, "claude") && (strings.Contains(s, "code") || strings.Contains(s, "verify") || strings.Contains(s, "verification") || strings.Contains(s, "sign in") || strings.Contains(s, "signing in") || strings.Contains(s, "登录") || strings.Contains(s, "验证码"))
}

func readMailBody(r io.Reader) string {
	mr, err := mail.CreateReader(r)
	if err != nil {
		b, _ := io.ReadAll(io.LimitReader(r, 64<<10))
		return decodeQPText(string(b))
	}
	var parts []string
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		switch p.Header.(type) {
		case *mail.InlineHeader:
			b, _ := io.ReadAll(io.LimitReader(p.Body, 64<<10))
			parts = append(parts, decodeQPText(string(b)))
		}
	}
	return strings.Join(parts, "\n")
}

// decodeQPText 处理 quoted-printable 软换行 / =3D，避免 magic-link 被拆断。
func decodeQPText(s string) string {
	if !strings.Contains(s, "=") {
		return s
	}
	if decoded, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(s))); err == nil && len(decoded) > 0 {
		out := string(decoded)
		// 解码后若仍含软换行残留，再清一次
		if strings.Contains(out, "magic-link#") || len(out) >= len(s)/2 {
			return out
		}
	}
	s = qpSoftBreak.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "=3D", "=")
	s = strings.ReplaceAll(s, "=3d", "=")
	return s
}

func extractMagicLink(body string) (nonce, encodedEmail string) {
	body = decodeQPText(body)
	m := magicLinkRe.FindStringSubmatch(body)
	if len(m) < 3 {
		return "", ""
	}
	return m[1], m[2]
}

func extractCode(text string) string {
	// 去掉 CSS 颜色 #737163 等，否则会被当成 6 位验证码
	cleaned := cssHexRe.ReplaceAllString(text, " ")
	lower := strings.ToLower(cleaned)
	for _, key := range []string{
		"verification code", "security code", "your code is", "code is",
		"code:", "验证码是", "验证码：", "验证码:", "验证码",
	} {
		idx := strings.Index(lower, key)
		if idx < 0 {
			continue
		}
		window := cleaned[idx:]
		if len(window) > 160 {
			window = window[:160]
		}
		if m := codeRe.FindStringSubmatch(window); len(m) > 1 {
			return m[1]
		}
	}
	// 仅在明文里找；若邮件是 magic-link 文案且无验证码关键词，不瞎取数字
	if strings.Contains(lower, "secure link") || strings.Contains(lower, "magic-link") || strings.Contains(lower, "sign in with the secure link") {
		return ""
	}
	if m := codeRe.FindStringSubmatch(cleaned); len(m) > 1 {
		all := codeRe.FindAllStringSubmatch(cleaned, -1)
		if len(all) > 0 {
			return all[len(all)-1][1]
		}
		return m[1]
	}
	return ""
}
