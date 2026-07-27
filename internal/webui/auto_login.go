package webui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/claude-20max-auto/claude-sepa/internal/claude"
	"github.com/claude-20max-auto/claude-sepa/internal/fingerprint"
	"github.com/claude-20max-auto/claude-sepa/internal/jobs"
	"github.com/claude-20max-auto/claude-sepa/internal/msmail"
	"github.com/claude-20max-auto/claude-sepa/internal/proxyutil"
)

// handleAccountsImport 批量导入微软账号池：email----password----clientId----refreshToken
func (s *Server) handleAccountsImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, err)
		return
	}
	lines := splitLines(req.Text)
	added, updated, err := s.Accounts.ImportLines(lines)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]any{
		"added":   added,
		"updated": updated,
		"skipped": updated, // 兼容旧前端字段名；语义为「已存在并更新」
		"emails":  msmail.EmailsFromLines(lines),
		"stats":   s.Accounts.Stats(),
		"items":   s.Accounts.List(),
	})
}

func (s *Server) handleAccountsList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"items": s.Accounts.List(),
		"stats": s.Accounts.Stats(),
	})
}

func (s *Server) handleAccountsClear(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if err := s.Accounts.ClearAll(); err != nil {
		writeErr(w, err)
		return
	}
	_ = s.Jobs.Clear()
	writeJSON(w, map[string]any{
		"ok":    true,
		"stats": s.Accounts.Stats(),
	})
}

func (s *Server) handleProxyTemplate(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, map[string]any{"template": s.ProxyTpl.GetTemplate()})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		Template string `json:"template"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, err)
		return
	}
	if err := s.ProxyTpl.SetTemplate(req.Template); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "template": s.ProxyTpl.GetTemplate()})
}

// handleProxyTemplateTest 生成一条随机 SID 代理并做出口 IP 检测。
func (s *Server) handleProxyTemplateTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		Template string `json:"template"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	tpl := strings.TrimSpace(req.Template)
	if tpl != "" {
		_ = s.ProxyTpl.SetTemplate(tpl)
	}
	proxyURL, sid, err := s.ProxyTpl.Next()
	if err != nil {
		writeErr(w, err)
		return
	}
	res, err := proxyutil.ProbeEgress(proxyURL, 20*time.Second)
	if err != nil {
		writeJSON(w, map[string]any{
			"ok":     false,
			"sid":    sid,
			"proxy":  proxyURL,
			"error":  err.Error(),
			"result": res,
		})
		return
	}
	writeJSON(w, map[string]any{
		"ok":     true,
		"sid":    sid,
		"proxy":  proxyURL,
		"exitIp": res["exitIp"],
		"result": res,
	})
}

// handleAutoRun 全自动：一号一协程并发。
func (s *Server) handleAutoRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		Count       int      `json:"count"`
		Country     string   `json:"country"`
		Plan        string   `json:"plan"`
		WaitSec     int      `json:"waitSec"`
		Concurrency int      `json:"concurrency"`
		Emails      []string `json:"emails"` // 指定则只跑这些邮箱（文本框顺序）
		Text        string   `json:"text"`   // 可选：从账号行解析 emails
		RetryFailed bool     `json:"retryFailed"` // 重试池内全部 failed（忽略文本框）
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, err)
		return
	}
	if req.Count <= 0 {
		req.Count = 1
	}
	if req.WaitSec <= 0 {
		req.WaitSec = 120
	}
	if req.Concurrency <= 0 {
		req.Concurrency = 1
	}
	if req.Concurrency > 50 {
		req.Concurrency = 50
	}
	if strings.TrimSpace(req.Country) == "" {
		req.Country = "DE"
	}

	emails := req.Emails
	if req.RetryFailed {
		emails = s.Accounts.FailedEmails()
		if len(emails) == 0 {
			writeErr(w, fmt.Errorf("没有 failed 账号可重试"))
			return
		}
	} else if len(emails) == 0 && strings.TrimSpace(req.Text) != "" {
		emails = msmail.EmailsFromLines(splitLines(req.Text))
	}

	// 清空旧任务日志，避免右侧仍显示上一次账号
	_ = s.Jobs.Clear()

	var accs []*msmail.Account
	var err error
	if len(emails) > 0 {
		// 只跑指定账号（文本框或 failed 列表），绝不误选池里其它旧号
		accs, err = s.Accounts.AcquireByEmails(emails)
	} else {
		// 兼容：未指定邮箱时按 idle 池取 N 个（仅把 failed 打回 idle；done 不动）
		_, _ = s.Accounts.ResetForRerun()
		accs, err = s.Accounts.AcquireIdle(req.Count)
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	if len(accs) == 0 {
		writeErr(w, fmt.Errorf("没有可用账号"))
		return
	}

	type resultItem struct {
		Email string `json:"email"`
		OK    bool   `json:"ok"`
		Error string `json:"error,omitempty"`
		Job   any    `json:"job,omitempty"`
	}
	results := make([]resultItem, len(accs))
	sem := make(chan struct{}, req.Concurrency)
	var wg sync.WaitGroup
	wait := time.Duration(req.WaitSec) * time.Second

	for i, acc := range accs {
		wg.Add(1)
		go func(i int, acc *msmail.Account) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			j, runErr := s.runOneAccount(acc, req.Country, req.Plan, wait)
			if runErr != nil {
				_ = s.Accounts.Mark(acc.ID, msmail.StatusFailed, runErr.Error())
				results[i] = resultItem{Email: acc.Email, OK: false, Error: runErr.Error(), Job: j}
				return
			}
			_ = s.Accounts.Mark(acc.ID, msmail.StatusDone, "")
			results[i] = resultItem{Email: acc.Email, OK: true, Job: j}
		}(i, acc)
	}
	wg.Wait()

	out := make([]any, 0, len(results))
	for _, r := range results {
		out = append(out, r)
	}
	writeJSON(w, map[string]any{
		"results":      out,
		"concurrency":  req.Concurrency,
		"accountStats": s.Accounts.Stats(),
		"fingerprints": fingerprint.LibrarySize(),
	})
}

func (s *Server) runOneAccount(acc *msmail.Account, country, plan string, waitCode time.Duration) (*jobs.Job, error) {
	proxyURL, sid, err := s.ProxyTpl.Next()
	if err != nil {
		return nil, fmt.Errorf("生成代理: %w", err)
	}
	_, _ = s.ProxyPool.AddLines([]string{proxyURL})
	item, err := s.ProxyPool.AcquireURL(proxyURL, "pending", acc.Email)
	if err != nil {
		item, err = s.ProxyPool.AcquireURL(proxyURL, "pending", acc.Email)
		if err != nil {
			return nil, fmt.Errorf("占用代理: %w", err)
		}
	}

	job, err := s.Jobs.Create(acc.Email, item.ID, proxyURL)
	if err != nil {
		_ = s.ProxyPool.Release(item.ID, false, "")
		return nil, err
	}
	_ = s.ProxyPool.SetBound(item.ID, job.ID, acc.Email)
	_ = s.Accounts.BindJob(acc.ID, job.ID)

	fp := fingerprint.NewSession()
	s.Jobs.Log(job.ID, fmt.Sprintf("绑定账号 %s", acc.Email))
	s.Jobs.Log(job.ID, fmt.Sprintf(
		"指纹=%s chrome=%s tls=%s lang=%s device=%s",
		fp.Profile.ID, fp.Profile.ChromeFull, fp.Profile.TLSProfile, fp.Profile.AcceptLanguage, fp.DeviceID[:8],
	))
	s.Jobs.Log(job.ID, fmt.Sprintf("代理 SID=%s（1号1IP）", sid))

	s.Jobs.Log(job.ID, "检测代理出口 IP...")
	egress, err := proxyutil.ProbeEgress(proxyURL, 20*time.Second)
	if err != nil {
		_ = s.ProxyPool.Release(item.ID, true, err.Error())
		s.failAccountJob(job.ID, item.ID, fmt.Errorf("代理检测失败: %w", err))
		return s.Jobs.Get(job.ID), err
	}
	exitIP := fmt.Sprint(egress["exitIp"])
	if exitIP != "" {
		_ = s.ProxyPool.SetExitIP(item.ID, exitIP)
	}
	s.Jobs.Log(job.ID, fmt.Sprintf("代理可用，出口 IP=%s latency=%vms", exitIP, egress["latencyMs"]))

	c, err := claude.NewWithOptions(claude.Options{ProxyURL: proxyURL, Session: fp})
	if err != nil {
		s.failAccountJob(job.ID, item.ID, err)
		return s.Jobs.Get(job.ID), err
	}
	s.Jobs.Log(job.ID, "TLS 指纹客户端已就绪，已 warmup 登录页")

	// —— 登录协议（一号一会话，单次完成，不重试）——
	// 1) GET  /api/auth/login_methods
	// 2) POST /api/auth/send_magic_link → pendingLogin
	// 3) IMAP 取本号新信：优先 magic-link nonce，其次 6 位码
	// 4) POST /api/auth/verify_magic_link（method=nonce 或 code）
	s.Jobs.Log(job.ID, "协议① GET /api/auth/login_methods")
	if _, err := c.LoginMethods(acc.Email); err != nil {
		s.failAccountJob(job.ID, item.ID, err)
		return s.Jobs.Get(job.ID), err
	}

	minUID, err := msmail.PeekMailboxUID(acc.Email, acc.ClientID, acc.RefreshToken)
	if err != nil {
		s.Jobs.Log(job.ID, "IMAP 水位警告: "+err.Error())
		minUID = 0
	} else {
		s.Jobs.Log(job.ID, fmt.Sprintf("IMAP UID 水位=%d", minUID))
	}
	since := time.Now().UTC()

	s.Jobs.Log(job.ID, "协议② POST /api/auth/send_magic_link")
	if err := c.SendMagicLink(acc.Email, "/onboarding?"); err != nil {
		s.failAccountJob(job.ID, item.ID, err)
		return s.Jobs.Get(job.ID), err
	}
	_ = s.Jobs.Update(job.ID, func(x *jobs.Job) { x.Phase = jobs.PhaseCodeSent })
	s.Jobs.Log(job.ID, "发码成功，pendingLogin="+c.TLS.GetCookie("pendingLogin"))

	s.Jobs.Log(job.ID, "协议③ IMAP 等待本号 magic-link / 验证码邮件...")
	hit, err := msmail.FetchClaudeCodeDetailed(acc.Email, acc.ClientID, acc.RefreshToken, msmail.FetchOpts{
		MinUID: minUID,
		Since:  since,
		Wait:   waitCode,
	})
	if err != nil {
		s.failAccountJob(job.ID, item.ID, fmt.Errorf("IMAP取码失败: %w", err))
		return s.Jobs.Get(job.ID), err
	}

	s.Jobs.Log(job.ID, "协议④ POST /api/auth/verify_magic_link")
	if hit.Nonce != "" {
		s.Jobs.Log(job.ID, fmt.Sprintf("取到 magic-link nonce (uid=%d from=%s)", hit.UID, hit.From))
		if _, err := c.VerifyMagicLinkNonce(acc.Email, hit.Nonce, hit.EncodedEmail); err != nil {
			s.failAccountJob(job.ID, item.ID, fmt.Errorf("nonce 校验失败: %w", err))
			return s.Jobs.Get(job.ID), err
		}
	} else {
		s.Jobs.Log(job.ID, fmt.Sprintf("取到验证码 %s (uid=%d from=%s)", hit.Code, hit.UID, hit.From))
		if _, err := c.VerifyMagicLink(acc.Email, hit.Code); err != nil {
			s.failAccountJob(job.ID, item.ID, fmt.Errorf("验证码校验失败: %w", err))
			return s.Jobs.Get(job.ID), err
		}
	}
	if c.SessionKey == "" {
		err := fmt.Errorf("验证成功但未拿到 sessionKey")
		s.failAccountJob(job.ID, item.ID, err)
		return s.Jobs.Get(job.ID), err
	}
	_ = c.RefreshAccount()
	_ = s.Jobs.Update(job.ID, func(x *jobs.Job) {
		x.Phase = jobs.PhaseVerified
		x.SessionKey = c.SessionKey
		x.OrgUUID = c.OrgUUID
		x.AccountUUID = c.AccountUUID
		x.Email = first(c.Email, acc.Email)
	})
	s.Jobs.Log(job.ID, "登录成功，sessionKey 已获取")

	// 结账复用同一 ProxyURL/sticky sid；先关掉登录客户端空闲连接，把隧道交给结账客户端
	c.CloseIdleConnections()

	j := s.Jobs.Get(job.ID)
	if err := s.autoCheckoutJob(j, first(country, "DE"), plan); err != nil {
		return s.Jobs.Get(job.ID), err
	}
	return s.Jobs.Get(job.ID), nil
}

func (s *Server) failAccountJob(jobID, proxyID string, err error) {
	s.Jobs.Log(jobID, "失败: "+err.Error())
	_ = s.Jobs.Update(jobID, func(x *jobs.Job) {
		x.Phase = jobs.PhaseFailed
		x.LastError = err.Error()
	})
	_ = proxyID
}

func splitLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.Split(text, "\n")
}

func shortUA(ua string) string {
	if i := strings.Index(ua, "Chrome/"); i >= 0 {
		end := i + len("Chrome/")
		for end < len(ua) && (ua[end] == '.' || (ua[end] >= '0' && ua[end] <= '9')) {
			end++
		}
		return ua[i:end]
	}
	if len(ua) > 40 {
		return ua[:40]
	}
	return ua
}
