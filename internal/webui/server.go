package webui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/claude-20max-auto/claude-sepa/internal/billingrand"
	"github.com/claude-20max-auto/claude-sepa/internal/claude"
	"github.com/claude-20max-auto/claude-sepa/internal/fingerprint"
	"github.com/claude-20max-auto/claude-sepa/internal/ibanpool"
	"github.com/claude-20max-auto/claude-sepa/internal/jobs"
	"github.com/claude-20max-auto/claude-sepa/internal/msmail"
	"github.com/claude-20max-auto/claude-sepa/internal/pool"
	"github.com/claude-20max-auto/claude-sepa/internal/proxysid"
	"github.com/claude-20max-auto/claude-sepa/internal/proxyutil"
	"github.com/claude-20max-auto/claude-sepa/internal/randomiban"
	"github.com/claude-20max-auto/claude-sepa/internal/sub2"
)

type Server struct {
	Addr      string
	DataDir   string
	ProxyPool *pool.Store
	ProxyTpl  *proxysid.Store
	Accounts  *msmail.Store
	Jobs      *jobs.Store
	Sub2Cfg   *sub2.ConfigStore
	IBANPool  *ibanpool.Store
	ExportDir string
	Mux       *http.ServeMux
}

func New(addr, dataDir string) (*Server, error) {
	if addr == "" {
		addr = "127.0.0.1:8787"
	}
	if dataDir == "" {
		dataDir = "data"
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	exportDir := filepath.Join(dataDir, "exports")
	_ = os.MkdirAll(exportDir, 0o755)

	pp, err := pool.NewStore(filepath.Join(dataDir, "proxy_pool.json"))
	if err != nil {
		return nil, err
	}
	pt, err := proxysid.NewStore(filepath.Join(dataDir, "proxy_template.json"))
	if err != nil {
		return nil, err
	}
	acc, err := msmail.NewStore(filepath.Join(dataDir, "ms_accounts.json"))
	if err != nil {
		return nil, err
	}
	js, err := jobs.NewStore(filepath.Join(dataDir, "jobs.json"))
	if err != nil {
		return nil, err
	}
	subCfg, err := sub2.NewConfigStore(filepath.Join(dataDir, "sub2api.json"))
	if err != nil {
		return nil, err
	}
	ibanPool, err := ibanpool.NewStore(filepath.Join(dataDir, "iban_pool.json"))
	if err != nil {
		return nil, err
	}
	s := &Server{
		Addr:      addr,
		DataDir:   dataDir,
		ProxyPool: pp,
		ProxyTpl:  pt,
		Accounts:  acc,
		Jobs:      js,
		Sub2Cfg:   subCfg,
		IBANPool:  ibanPool,
		ExportDir: exportDir,
		Mux:       http.NewServeMux(),
	}
	s.routes()
	return s, nil
}

func (s *Server) routes() {
	s.Mux.HandleFunc("/", s.handleIndex)
	s.Mux.HandleFunc("/api/health", s.handleHealth)

	s.Mux.HandleFunc("/api/accounts", s.handleAccountsList)
	s.Mux.HandleFunc("/api/accounts/import", s.handleAccountsImport)
	s.Mux.HandleFunc("/api/proxy-template", s.handleProxyTemplate)
	s.Mux.HandleFunc("/api/proxy-template/test", s.handleProxyTemplateTest)
	s.Mux.HandleFunc("/api/sub2-config", s.handleSub2Config)
	s.Mux.HandleFunc("/api/sub2-config/test", s.handleSub2Test)
	s.Mux.HandleFunc("/api/fingerprints", s.handleFingerprints)
	s.Mux.HandleFunc("/api/auto-run", s.handleAutoRun)

	s.Mux.HandleFunc("/api/proxies", s.handleProxies)
	s.Mux.HandleFunc("/api/proxies/import", s.handleProxyImport)
	s.Mux.HandleFunc("/api/proxies/test", s.handleProxyTest)
	s.Mux.HandleFunc("/api/proxies/reset", s.handleProxyReset)
	s.Mux.HandleFunc("/api/proxies/clear-idle", s.handleProxyClearIdle)
	s.Mux.HandleFunc("/api/proxies/delete", s.handleProxyDelete)

	s.Mux.HandleFunc("/api/iban/generate", s.handleIBANGenerate)
	s.Mux.HandleFunc("/api/iban-pool", s.handleIBANPool)
	s.Mux.HandleFunc("/api/iban-pool/clear", s.handleIBANPoolClear)

	s.Mux.HandleFunc("/api/jobs", s.handleJobs)
	s.Mux.HandleFunc("/api/jobs/create", s.handleJobCreate)
	s.Mux.HandleFunc("/api/jobs/send-code", s.handleJobSendCode)
	s.Mux.HandleFunc("/api/jobs/verify", s.handleJobVerify)
	s.Mux.HandleFunc("/api/jobs/checkout", s.handleJobCheckout)
	s.Mux.HandleFunc("/api/jobs/auto-checkout", s.handleJobAutoCheckout)
	s.Mux.HandleFunc("/api/jobs/check-status", s.handleJobCheckStatus)
	s.Mux.HandleFunc("/api/jobs/finish-post", s.handleJobFinishPost)
	s.Mux.HandleFunc("/api/jobs/export-sub2json", s.handleJobExport)
	s.Mux.HandleFunc("/api/billing/random", s.handleBillingRandom)
	s.Mux.HandleFunc("/api/jobs/get", s.handleJobGet)
	s.Mux.HandleFunc("/api/jobs/release-proxy", s.handleJobReleaseProxy)
}

func (s *Server) ListenAndServe() error {
	fmt.Printf("UI 已启动: http://%s\n", s.Addr)
	return http.ListenAndServe(s.Addr, s.Mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"ok": true, "time": time.Now()})
}

func (s *Server) handleFingerprints(w http.ResponseWriter, r *http.Request) {
	samples := fingerprint.Library()
	writeJSON(w, map[string]any{
		"items":       samples,
		"sampleCount": len(samples),
		"spaceSize":   fingerprint.LibrarySize(),
		"note":        "每次 NewSession 加权随机组合 Chrome×OS×语言×GREASE，一号一指纹",
	})
}

func (s *Server) handleProxies(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"items": s.ProxyPool.List(),
		"stats": s.ProxyPool.Stats(),
	})
}

func (s *Server) handleProxyImport(w http.ResponseWriter, r *http.Request) {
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
	lines := strings.Split(strings.ReplaceAll(req.Text, "\r\n", "\n"), "\n")
	n, err := s.ProxyPool.AddLines(lines)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"added": n, "stats": s.ProxyPool.Stats()})
}

func (s *Server) handleProxyTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, err)
		return
	}
	proxyURL := req.URL
	if req.ID != "" {
		it := s.ProxyPool.Get(req.ID)
		if it == nil {
			writeErr(w, fmt.Errorf("代理不存在"))
			return
		}
		proxyURL = it.URL
	}
	res, err := proxyutil.Probe(proxyURL, "", 25*time.Second)
	if err != nil {
		if req.ID != "" {
			_ = s.ProxyPool.Release(req.ID, true, err.Error())
		}
		writeErr(w, err)
		return
	}
	exitIP := ""
	if body, ok := res["body"].(string); ok {
		var m map[string]any
		if json.Unmarshal([]byte(body), &m) == nil {
			if ip, ok := m["ip"].(string); ok {
				exitIP = ip
			}
		}
		if exitIP == "" {
			exitIP = body
		}
	}
	if req.ID != "" && exitIP != "" {
		_ = s.ProxyPool.SetExitIP(req.ID, exitIP)
	}
	res["exitIp"] = exitIP
	writeJSON(w, res)
}

func (s *Server) handleProxyReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if err := s.ProxyPool.ResetUsedToIdle(); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "stats": s.ProxyPool.Stats()})
}

func (s *Server) handleProxyClearIdle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if err := s.ProxyPool.ClearIdle(); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "stats": s.ProxyPool.Stats()})
}

func (s *Server) handleProxyDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, err)
		return
	}
	if err := s.ProxyPool.Delete(req.ID); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) handleJobs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"items": s.Jobs.List()})
}

func (s *Server) handleJobGet(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	j := s.Jobs.Get(id)
	if j == nil {
		writeErr(w, fmt.Errorf("任务不存在"))
		return
	}
	writeJSON(w, j)
}

func (s *Server) handleIBANGenerate(w http.ResponseWriter, r *http.Request) {
	country := r.URL.Query().Get("country")
	if country == "" {
		country = "DE"
	}
	iban, err := randomiban.Generate(country)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]any{
		"iban":    iban,
		"country": strings.ToUpper(country),
		"source":  "randomiban.com algorithm (mapp4.js)",
	})
}

func (s *Server) handleIBANPool(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", 405)
		return
	}
	if s.IBANPool == nil {
		writeJSON(w, map[string]any{"count": 0, "totalUses": 0, "items": []any{}})
		return
	}
	stats := s.IBANPool.Stats()
	items := s.IBANPool.List(30)
	writeJSON(w, map[string]any{
		"count":     stats["count"],
		"totalUses": stats["totalUses"],
		"byCountry": stats["byCountry"],
		"items":     items,
	})
}

func (s *Server) handleIBANPoolClear(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if s.IBANPool == nil {
		writeErr(w, fmt.Errorf("IBAN 复用库未初始化"))
		return
	}
	if err := s.IBANPool.Clear(); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "count": 0, "totalUses": 0})
}

// recordIBANSuccess 仅在有订阅/entitled 时入库；返回是否写入成功。
func (s *Server) recordIBANSuccess(iban, country, email string) bool {
	if s.IBANPool == nil || strings.TrimSpace(iban) == "" {
		return false
	}
	if err := s.IBANPool.RecordSuccess(iban, country, email); err != nil {
		return false
	}
	return true
}

func checkoutIBANRecordOK(st *claude.CheckoutStatusResp, _ bool) bool {
	if st == nil {
		return false
	}
	// 必须有订阅或 entitled；单独 SEPAPending 不够（超时 stub 也可能带 pending）
	return st.SEPASubmitOK()
}

func (s *Server) handleBillingRandom(w http.ResponseWriter, r *http.Request) {
	country := r.URL.Query().Get("country")
	p, err := billingrand.Random(country)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, p)
}

func (s *Server) handleJobSendCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		JobID string `json:"jobId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, err)
		return
	}
	j := s.Jobs.Get(req.JobID)
	if j == nil {
		writeErr(w, fmt.Errorf("任务不存在"))
		return
	}
	c, err := claude.NewWithOptions(claude.Options{ProxyURL: j.ProxyURL})
	if err != nil {
		writeErr(w, err)
		return
	}
	s.Jobs.Log(j.ID, "探测代理出口 IP...")
	if probe, err := proxyutil.Probe(j.ProxyURL, "", 25*time.Second); err == nil {
		if body, ok := probe["body"].(string); ok {
			var m map[string]any
			ip := body
			if json.Unmarshal([]byte(body), &m) == nil {
				if v, ok := m["ip"].(string); ok {
					ip = v
				}
			}
			_ = s.ProxyPool.SetExitIP(j.ProxyID, ip)
			_ = s.Jobs.Update(j.ID, func(x *jobs.Job) { x.ExitIP = ip })
			s.Jobs.Log(j.ID, "出口 IP: "+ip)
		}
	} else {
		s.Jobs.Log(j.ID, "代理探测失败: "+err.Error())
	}

	s.Jobs.Log(j.ID, "发送验证码到 "+j.Email)
	if _, err := c.LoginMethods(j.Email); err != nil {
		s.failJob(j.ID, j.ProxyID, err)
		writeErr(w, err)
		return
	}
	if err := c.SendMagicLink(j.Email, "/onboarding?"); err != nil {
		s.failJob(j.ID, j.ProxyID, err)
		writeErr(w, err)
		return
	}
	_ = s.Jobs.Update(j.ID, func(x *jobs.Job) {
		x.Phase = jobs.PhaseCodeSent
		x.LastError = ""
	})
	s.Jobs.Log(j.ID, "验证码已发送")
	writeJSON(w, s.Jobs.Get(j.ID))
}

func (s *Server) handleJobVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		JobID      string `json:"jobId"`
		Code       string `json:"code"`
		SessionKey string `json:"sessionKey"` // 可选：浏览器风控通过后直接贴 sessionKey
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, err)
		return
	}
	j := s.Jobs.Get(req.JobID)
	if j == nil {
		writeErr(w, fmt.Errorf("任务不存在"))
		return
	}
	c, err := claude.NewWithOptions(claude.Options{ProxyURL: j.ProxyURL})
	if err != nil {
		writeErr(w, err)
		return
	}

	if strings.TrimSpace(req.SessionKey) != "" {
		if err := c.SetSessionKey(req.SessionKey); err != nil {
			writeErr(w, err)
			return
		}
		if err := c.RefreshAccount(); err != nil {
			writeErr(w, err)
			return
		}
	} else {
		if strings.TrimSpace(req.Code) == "" {
			writeErr(w, fmt.Errorf("需要 code 或 sessionKey"))
			return
		}
		s.Jobs.Log(j.ID, "验证邮箱验证码...")
		if _, err := c.VerifyMagicLink(j.Email, strings.TrimSpace(req.Code)); err != nil {
			s.Jobs.Log(j.ID, "验证失败: "+err.Error()+"（若有风控，可粘贴浏览器 sessionKey）")
			writeErr(w, err)
			return
		}
		if c.SessionKey == "" {
			writeErr(w, fmt.Errorf("验证成功但未拿到 sessionKey，请改用浏览器 sessionKey"))
			return
		}
		if err := c.RefreshAccount(); err != nil {
			// verify 已成功时 bootstrap 失败不致命
			s.Jobs.Log(j.ID, "bootstrap 警告: "+err.Error())
		}
	}

	_ = s.Jobs.Update(j.ID, func(x *jobs.Job) {
		x.Phase = jobs.PhaseVerified
		x.SessionKey = c.SessionKey
		x.OrgUUID = c.OrgUUID
		x.AccountUUID = c.AccountUUID
		x.LastError = ""
		if c.Email != "" {
			x.Email = c.Email
		}
	})
	s.Jobs.Log(j.ID, "登录成功，已拿到 sessionKey")
	writeJSON(w, s.Jobs.Get(j.ID))
}

func (s *Server) handleJobCheckout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		JobID    string `json:"jobId"`
		IBAN     string `json:"iban"`
		Name     string `json:"name"`
		Country  string `json:"country"`
		Line1    string `json:"line1"`
		Line2    string `json:"line2"`
		City     string `json:"city"`
		State    string `json:"state"`
		Postal   string `json:"postal"`
		Plan     string `json:"plan"`
		Interval string `json:"billingInterval"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, err)
		return
	}
	j := s.Jobs.Get(req.JobID)
	if j == nil {
		writeErr(w, fmt.Errorf("任务不存在"))
		return
	}
	if j.SessionKey == "" {
		writeErr(w, fmt.Errorf("请先完成验证/登录"))
		return
	}

	country := first(req.Country, "DE")
	iban := strings.TrimSpace(req.IBAN)
	if iban == "" {
		if s.IBANPool != nil {
			if picked := s.IBANPool.Pick(country); picked.Found {
				iban = picked.IBAN
				s.Jobs.Log(j.ID, fmt.Sprintf("复用库 IBAN: %s (useCount=%d)", iban, picked.UseCount))
			}
		}
		if iban == "" {
			gen, err := randomiban.Generate(country)
			if err != nil {
				writeErr(w, fmt.Errorf("自动获取 IBAN 失败: %w", err))
				return
			}
			iban = gen
			s.Jobs.Log(j.ID, "新生成 IBAN: "+iban)
		}
	}

	c, err := claude.NewWithOptions(claude.Options{SessionKey: j.SessionKey, ProxyURL: j.ProxyURL, SkipWarmup: true})
	if err != nil {
		writeErr(w, err)
		return
	}
	_ = s.Jobs.Update(j.ID, func(x *jobs.Job) {
		x.Phase = jobs.PhaseCheckout
		x.LastError = ""
		x.Billing = map[string]any{
			"name": req.Name, "country": country, "line1": req.Line1, "line2": req.Line2,
			"city": req.City, "postalCode": req.Postal, "iban": iban,
		}
	})
	s.Jobs.Log(j.ID, "开始 SEPA 结账...")

	result, err := c.RunSEPACheckout(claude.CheckoutOptions{
		Plan:            first(req.Plan, "max_20x"),
		BillingInterval: first(req.Interval, "monthly"),
		IPCountryHint:   country,
		IBAN:            iban,
		Address: claude.BillingAddress{
			Name:       req.Name,
			Email:      j.Email,
			Line1:      req.Line1,
			Line2:      req.Line2,
			City:       req.City,
			State:      req.State,
			PostalCode: req.Postal,
			Country:    strings.ToUpper(first(req.Country, "DE")),
		},
		PollInterval: 3 * time.Second,
		PollTimeout:  2 * time.Minute,
	})
	if result != nil {
		_ = s.Jobs.Update(j.ID, func(x *jobs.Job) {
			x.CheckoutID = result.SessionID
			if result.Status != nil {
				x.Subscription = result.Status.SubscriptionID
				x.Entitled = result.Status.Entitled
				x.PaymentStatus = result.Status.PaymentStatus
			}
		})
	}
	if err != nil {
		s.Jobs.Log(j.ID, "结账未完成: "+err.Error())
		_ = s.Jobs.Update(j.ID, func(x *jobs.Job) { x.LastError = err.Error() })
		writeErr(w, err)
		return
	}
	if result != nil && result.Status != nil {
		s.Jobs.Log(j.ID, "付款状态："+first(result.Status.PaymentStatus, "-"))
		if result.Status.SubscriptionCreated() {
			s.Jobs.Log(j.ID, "订阅记录：已创建")
		}
		if result.SEPAPending || result.Status.PaymentStatus == "unpaid" {
			s.Jobs.Log(j.ID, "SEPA 是异步付款，请等待 Claude Billing/邮件更新，不要重复付款。")
		}
		if checkoutIBANRecordOK(result.Status, result.SEPAPending) {
			if s.recordIBANSuccess(iban, country, j.Email) {
				s.Jobs.Log(j.ID, "IBAN 已写入复用库")
			} else {
				s.Jobs.Log(j.ID, "IBAN 写入复用库失败")
			}
		}
	}
	_ = s.ProxyPool.MarkUsed(j.ProxyID)
	_ = s.Jobs.Update(j.ID, func(x *jobs.Job) { x.Phase = jobs.PhaseDone; x.LastError = "" })
	s.Jobs.Log(j.ID, "结账提交成功，代理标记为 used")
	writeJSON(w, s.Jobs.Get(j.ID))
}

func (s *Server) mergeSub2Config(req sub2.Config) sub2.Config {
	cur := s.Sub2Cfg.Get()
	if strings.TrimSpace(req.URL) == "" {
		req.URL = cur.URL
	}
	if strings.TrimSpace(req.Email) == "" {
		req.Email = cur.Email
	}
	if strings.TrimSpace(req.APIKey) == "" {
		req.APIKey = cur.APIKey
	}
	if strings.TrimSpace(req.Password) == "" {
		req.Password = cur.Password
	}
	if strings.TrimSpace(req.Group) == "" {
		req.Group = cur.Group
	}
	if req.Concurrency <= 0 {
		req.Concurrency = cur.Concurrency
	}
	return req
}

func (s *Server) handleSub2Config(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, s.Sub2Cfg.PublicView())
	case http.MethodPost:
		var req sub2.Config
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, err)
			return
		}
		req = s.mergeSub2Config(req)
		if err := s.Sub2Cfg.Set(req); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, s.Sub2Cfg.PublicView())
	default:
		http.Error(w, "method not allowed", 405)
	}
}

// handleSub2Test 对齐 gpt-register：鉴权 + GET /admin/accounts 探测；可选解析分组。
func (s *Server) handleSub2Test(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req sub2.Config
	_ = json.NewDecoder(r.Body).Decode(&req)
	cfg := s.mergeSub2Config(req)
	result, err := sub2.ProbeConnection(cfg)
	if result == nil {
		writeErr(w, err)
		return
	}
	if err != nil {
		// 用 error 字段让前端 api() 走失败分支，同时带上探测详情
		msg := result.Message
		if msg == "" {
			msg = err.Error()
		}
		writeJSON(w, map[string]any{
			"ok":       false,
			"error":    msg,
			"result":   result,
			"authMode": result.AuthMode,
		})
		return
	}
	writeJSON(w, map[string]any{
		"ok":     true,
		"result": result,
	})
}

func (s *Server) handleJobExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		JobID      string `json:"jobId"`
		Upload     bool   `json:"upload"`
		ExportJSON *bool  `json:"exportJson"` // 默认 true
		ExportSK   bool   `json:"exportSk"`   // 额外 email----sessionKey txt
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, err)
		return
	}
	exportJSON := true
	if req.ExportJSON != nil {
		exportJSON = *req.ExportJSON
	}

	var targets []*jobs.Job
	if strings.TrimSpace(req.JobID) != "" {
		j := s.Jobs.Get(req.JobID)
		if j == nil || j.SessionKey == "" {
			writeErr(w, fmt.Errorf("指定任务不可导出（需要已登录 sessionKey）"))
			return
		}
		targets = []*jobs.Job{j}
	} else {
		for _, j := range s.Jobs.List() {
			if j != nil && strings.TrimSpace(j.SessionKey) != "" {
				targets = append(targets, j)
			}
		}
	}
	if len(targets) == 0 {
		writeErr(w, fmt.Errorf("没有可导出的任务（需要已登录 sessionKey）"))
		return
	}

	// 单任务：保持原行为（每号单独文件）
	if len(targets) == 1 {
		result, err := s.exportPushJob(targets[0], exportJSON, req.ExportSK, req.Upload)
		if err != nil {
			msg := err.Error()
			if result != nil && result.SKTxtPath != "" {
				msg += "（sk 文本已写出: " + result.SKTxtPath + "）"
			}
			writeErr(w, fmt.Errorf("%s", msg))
			return
		}
		cfg := s.Sub2Cfg.Get()
		resp := map[string]any{
			"path":          result.ExportPath,
			"skTxtPath":     result.SKTxtPath,
			"payload":       result.Payload,
			"jobId":         targets[0].ID,
			"count":         1,
			"ok":            1,
			"fail":          0,
			"authUrl":       result.AuthURL,
			"config":        map[string]any{"url": cfg.URL, "group": cfg.Group},
			"resolvedGroup": result.ResolvedGroup,
		}
		if result.Uploaded {
			resp["uploaded"] = true
			resp["accountId"] = result.AccountID
			resp["accountName"] = result.AccountName
		}
		writeJSON(w, resp)
		return
	}

	// 多任务：合并为一个批次 JSON / 一个 sk 文本；推送则逐个 POST
	batch, err := s.exportPushJobs(targets, exportJSON, req.ExportSK, req.Upload)
	if err != nil && batch.OK == 0 {
		writeErr(w, err)
		return
	}
	resp := map[string]any{
		"path":      batch.ExportPath,
		"skTxtPath": batch.SKTxtPath,
		"count":     len(targets),
		"ok":        batch.OK,
		"fail":      batch.Fail,
		"uploaded":  batch.Uploaded,
		"errors":    batch.Errors,
		"emails":    batch.Emails,
	}
	if err != nil {
		resp["warning"] = err.Error()
	}
	writeJSON(w, resp)
}

type batchExportResult struct {
	ExportPath string
	SKTxtPath  string
	OK         int
	Fail       int
	Uploaded   int
	Emails     []string
	Errors     []string
}

// exportPushJobs 批量：OAuth 换票后合并写一个 JSON / 一个 sk；可选逐个推送。
func (s *Server) exportPushJobs(list []*jobs.Job, exportJSON, exportSK, doPush bool) (*batchExportResult, error) {
	out := &batchExportResult{}
	cfg := s.Sub2Cfg.Get()
	var payloads []sub2.AccountPayload
	var skLines []string
	stamp := time.Now().Format("20060102_150405")

	for _, j := range list {
		if j == nil || strings.TrimSpace(j.SessionKey) == "" {
			continue
		}
		s.Jobs.Log(j.ID, fmt.Sprintf("批量导出/推送开始（共 %d 个已登录任务）…", len(list)))
		needOAuth := exportJSON || doPush
		result, err := sub2.ExportAndPush(sub2.ExportInput{
			SessionKey:  j.SessionKey,
			ProxyURL:    j.ProxyURL,
			Email:       j.Email,
			OrgUUID:     j.OrgUUID,
			AccountUUID: j.AccountUUID,
			Notes:       "Imported from Claude SEPA Helper",
			Concurrency: cfg.Concurrency,
			ExportJSON:  false,
			ExportSKTxt: false,
			OAuthOnly:   needOAuth,
		}, cfg, "", doPush)
		if err != nil {
			out.Fail++
			msg := j.Email + ": " + err.Error()
			out.Errors = append(out.Errors, msg)
			s.Jobs.Log(j.ID, "批量导出/推送失败: "+err.Error())
			continue
		}
		out.OK++
		out.Emails = append(out.Emails, j.Email)
		if exportSK {
			email := strings.TrimSpace(j.Email)
			if email == "" {
				email = "unknown"
			}
			skLines = append(skLines, email+"----"+strings.TrimSpace(j.SessionKey))
		}
		if exportJSON && hasAccessToken(result.Payload.Credentials) {
			payloads = append(payloads, result.Payload)
		}
		if result.Uploaded {
			out.Uploaded++
			msg := "已推送到 sub2api"
			if result.AccountID != "" {
				msg += "（账号 ID: " + result.AccountID + "）"
			}
			s.Jobs.Log(j.ID, msg)
			if result.ResolvedGroup > 0 {
				s.Jobs.Log(j.ID, fmt.Sprintf("推送使用分组 group_ids=[%d]（配置=%s）", result.ResolvedGroup, cfg.Group))
			}
		}
	}

	if exportSK && len(skLines) > 0 {
		if err := os.MkdirAll(s.ExportDir, 0o755); err != nil {
			return out, err
		}
		path := filepath.Join(s.ExportDir, fmt.Sprintf("batch_sk_%s.txt", stamp))
		if err := os.WriteFile(path, []byte(strings.Join(skLines, "\n")+"\n"), 0o600); err != nil {
			return out, err
		}
		out.SKTxtPath = path
		for _, j := range list {
			if j != nil && j.SessionKey != "" {
				s.Jobs.Log(j.ID, "已写入批量 sk 文本: "+path)
			}
		}
	}
	if exportJSON && len(payloads) > 0 {
		if err := os.MkdirAll(s.ExportDir, 0o755); err != nil {
			return out, err
		}
		path := filepath.Join(s.ExportDir, fmt.Sprintf("batch_%daccounts_%s.json", len(payloads), stamp))
		if err := sub2.WriteJSON(path, sub2.BuildBatchFile(payloads...)); err != nil {
			return out, err
		}
		out.ExportPath = path
		for _, j := range list {
			if j == nil || j.SessionKey == "" {
				continue
			}
			_ = s.Jobs.Update(j.ID, func(x *jobs.Job) { x.Sub2JSONPath = path })
			s.Jobs.Log(j.ID, "已写入批量 OAuth JSON: "+path)
		}
	}

	if out.OK == 0 && out.Fail > 0 {
		return out, fmt.Errorf("全部失败（%d）：%s", out.Fail, strings.Join(out.Errors, "; "))
	}
	if out.Fail > 0 {
		return out, fmt.Errorf("部分失败 %d/%d", out.Fail, out.OK+out.Fail)
	}
	return out, nil
}

func hasAccessToken(m map[string]any) bool {
	if m == nil {
		return false
	}
	v, ok := m["access_token"]
	return ok && v != nil && strings.TrimSpace(fmt.Sprint(v)) != ""
}

// exportPushJob：OAuth（generate-auth-url 链路）→ 批次 JSON；可选 email----sk txt；推送 POST /accounts。
func (s *Server) exportPushJob(j *jobs.Job, exportJSON, exportSK, doPush bool) (*sub2.PushResult, error) {
	cfg := s.Sub2Cfg.Get()
	exportDir := ""
	if exportJSON || exportSK {
		exportDir = s.ExportDir
	}
	// 与登录/结账共用任务绑定的 ProxyURL（同一 sticky sid），不另开新会话
	proxyURL := j.ProxyURL
	if exportJSON || doPush {
		s.Jobs.Log(j.ID, "OAuth：generate-auth-url 链路（沿用任务代理会话）…")
	}
	result, err := sub2.ExportAndPush(sub2.ExportInput{
		SessionKey:  j.SessionKey,
		ProxyURL:    proxyURL,
		Email:       j.Email,
		OrgUUID:     j.OrgUUID,
		AccountUUID: j.AccountUUID,
		Notes:       "Imported from Claude SEPA Helper",
		Concurrency: cfg.Concurrency,
		ExportJSON:  exportJSON,
		ExportSKTxt: exportSK,
	}, cfg, exportDir, doPush)
	if err != nil {
		return result, err
	}
	if result.AuthURL != "" {
		s.Jobs.Log(j.ID, "已生成授权链接（与 sub2api generate-auth-url 同构）")
	}
	if result.ExportPath != "" {
		_ = s.Jobs.Update(j.ID, func(x *jobs.Job) { x.Sub2JSONPath = result.ExportPath })
		s.Jobs.Log(j.ID, "已导出 OAuth JSON: "+result.ExportPath)
	}
	if result.SKTxtPath != "" {
		s.Jobs.Log(j.ID, "已导出 email----sk: "+result.SKTxtPath)
	}
	// group_ids 仅写入导出/推送 payload，与 OAuth 换票无关；只在真正推送时打日志
	if doPush && result.ResolvedGroup > 0 {
		s.Jobs.Log(j.ID, fmt.Sprintf("推送使用分组 group_ids=[%d]（配置=%s）", result.ResolvedGroup, cfg.Group))
	}
	if result.Uploaded {
		msg := "已推送到 sub2api"
		if result.AccountID != "" {
			msg += "（账号 ID: " + result.AccountID + "）"
		}
		s.Jobs.Log(j.ID, msg)
	}
	return result, nil
}

func (s *Server) handleJobReleaseProxy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		JobID   string `json:"jobId"`
		MarkBad bool   `json:"markBad"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, err)
		return
	}
	j := s.Jobs.Get(req.JobID)
	if j == nil {
		writeErr(w, fmt.Errorf("任务不存在"))
		return
	}
	if err := s.ProxyPool.Release(j.ProxyID, req.MarkBad, j.LastError); err != nil {
		writeErr(w, err)
		return
	}
	s.Jobs.Log(j.ID, "已释放代理")
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) failJob(jobID, proxyID string, err error) {
	s.Jobs.Log(jobID, "失败: "+err.Error()+"（代理保持 assigned，可重试或手动释放）")
	_ = s.Jobs.Update(jobID, func(x *jobs.Job) {
		x.Phase = jobs.PhaseFailed
		x.LastError = err.Error()
	})
	// 一号一 IP：失败不自动丢弃代理，避免换 IP；需要时点「释放当前代理」
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(400)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
}

func first(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func maskProxy(u string) string {
	if len(u) <= 24 {
		return u
	}
	return u[:12] + "..." + u[len(u)-8:]
}
