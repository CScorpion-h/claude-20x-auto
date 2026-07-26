package webui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/claude-20max-auto/claude-sepa/internal/billingrand"
	"github.com/claude-20max-auto/claude-sepa/internal/claude"
	"github.com/claude-20max-auto/claude-sepa/internal/jobs"
)

// handleJobAutoCheckout 已登录任务：随机账单 + IBAN + SEPA 结账。
func (s *Server) handleJobAutoCheckout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		JobID   string `json:"jobId"`
		Country string `json:"country"`
		Plan    string `json:"plan"`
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
	if err := s.autoCheckoutJob(j, req.Country, req.Plan); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, s.Jobs.Get(j.ID))
}

func (s *Server) autoCheckoutJob(j *jobs.Job, country, plan string) error {
	if country == "" {
		country = "DE"
	}
	profile, err := billingrand.Random(country)
	if err != nil {
		return err
	}
	// 优先复用库；库空则保留 billingrand 新生成的 IBAN
	if s.IBANPool != nil {
		if picked := s.IBANPool.Pick(country); picked.Found {
			profile.IBAN = picked.IBAN
			s.Jobs.Log(j.ID, fmt.Sprintf("复用库 IBAN: %s (useCount=%d)", profile.IBAN, picked.UseCount))
		} else {
			s.Jobs.Log(j.ID, "新生成 IBAN: "+profile.IBAN)
		}
	} else {
		s.Jobs.Log(j.ID, "新生成 IBAN: "+profile.IBAN)
	}
	s.Jobs.Log(j.ID, fmt.Sprintf("随机账单: %s / %s %s, %s %s", profile.Name, profile.Line1, profile.City, profile.PostalCode, profile.Country))

	_ = s.Jobs.Update(j.ID, func(x *jobs.Job) {
		x.Phase = jobs.PhaseCheckout
		x.LastError = ""
		x.Billing = map[string]any{
			"name":       profile.Name,
			"country":    profile.Country,
			"line1":      profile.Line1,
			"line2":      profile.Line2,
			"city":       profile.City,
			"postalCode": profile.PostalCode,
			"iban":       profile.IBAN,
		}
	})

	c, err := claude.NewWithOptions(claude.Options{
		SessionKey: j.SessionKey,
		ProxyURL:   j.ProxyURL,
		SkipWarmup: true,
	})
	if err != nil {
		return err
	}

	s.Jobs.Log(j.ID, "开始全自动 SEPA 结账（Stripe 经同 TLS/代理会话）...")
	result, err := c.RunSEPACheckout(claude.CheckoutOptions{
		Plan:            first(plan, "max_20x"),
		BillingInterval: "monthly",
		IPCountryHint:   profile.Country,
		IBAN:            profile.IBAN,
		Address:         profile.ToBilling(j.Email),
		PollInterval:    3 * time.Second,
		PollTimeout:     120 * time.Second,
		Log:             func(m string) { s.Jobs.Log(j.ID, m) },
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
		return err
	}

	// 对齐扩展：SEPA 异步，unpaid + 订阅已创建 = 成功，勿重复付款
	pay := ""
	subID := ""
	if result.Status != nil {
		pay = result.Status.PaymentStatus
		subID = result.Status.SubscriptionID
	}
	s.Jobs.Log(j.ID, "付款状态："+first(pay, "-"))
	if subID != "" {
		s.Jobs.Log(j.ID, "订阅记录：已创建（"+subID+"）")
	} else if result.Status != nil && result.Status.Entitled {
		s.Jobs.Log(j.ID, "订阅记录：已 entitled")
	}
	if result.SEPAPending || (pay == "unpaid" && subID != "") {
		s.Jobs.Log(j.ID, "SEPA 是异步付款，请等待 Claude Billing/邮件更新，不要重复付款。")
	}
	// 成功路径：须有订阅/entitled 才写入复用库
	if checkoutIBANRecordOK(result.Status, result.SEPAPending) {
		if s.recordIBANSuccess(profile.IBAN, profile.Country, j.Email) {
			s.Jobs.Log(j.ID, "IBAN 已写入复用库")
		} else {
			s.Jobs.Log(j.ID, "IBAN 写入复用库失败")
		}
	}

	s.Jobs.Log(j.ID, "完成 onboarding...")
	if err := c.FinishOnboarding(profile.DisplayName, profile.Name); err != nil {
		s.Jobs.Log(j.ID, "onboarding 警告: "+err.Error())
	}

	// 订阅提交成功后同意 privacy（accept_.har），再导出/推送
	s.Jobs.Log(j.ID, "同意 privacy: PATCH /api/account/settings {grove_enabled:true}")
	if err := c.AcceptPrivacy(); err != nil {
		s.Jobs.Log(j.ID, "同意 privacy 失败: "+err.Error())
		_ = s.Jobs.Update(j.ID, func(x *jobs.Job) {
			x.Phase = jobs.PhaseFailed
			x.LastError = "privacy: " + err.Error()
		})
		return fmt.Errorf("同意 privacy 失败: %w", err)
	}
	s.Jobs.Log(j.ID, "privacy 已同意（grove_enabled + experiences dismiss）")

	s.applyReadonlySubscriptionCheck(j.ID, c)

	_ = s.ProxyPool.MarkUsed(j.ProxyID)
	_ = s.Jobs.Update(j.ID, func(x *jobs.Job) {
		x.Phase = jobs.PhaseDone
		x.LastError = ""
	})
	s.Jobs.Log(j.ID, "全自动链路完成（结账提交 → privacy → 可导出/推送）")

	// privacy 成功后再按配置导出 / 推送（同一任务只自动导出一次）
	return s.maybeAutoExport(j.ID)
}

// handleJobFinishPost：结账已提交但轮询中断时，续跑 onboarding / privacy / 导出（不再付款）。
func (s *Server) handleJobFinishPost(w http.ResponseWriter, r *http.Request) {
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
		for _, it := range s.Jobs.List() {
			if it.SessionKey != "" {
				j = it
				break
			}
		}
	}
	if j == nil || j.SessionKey == "" {
		writeErr(w, fmt.Errorf("没有可续跑的任务（需已登录）"))
		return
	}
	if err := s.finishPostCheckout(j); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, s.Jobs.Get(j.ID))
}

func (s *Server) finishPostCheckout(j *jobs.Job) error {
	c, err := claude.NewWithOptions(claude.Options{
		SessionKey: j.SessionKey,
		ProxyURL:   j.ProxyURL,
		SkipWarmup: true,
	})
	if err != nil {
		return err
	}
	if j.OrgUUID != "" {
		c.OrgUUID = j.OrgUUID
	}
	_ = c.EnsureOrg()

	display := j.Email
	fullName := j.Email
	if j.Billing != nil {
		if n, ok := j.Billing["name"].(string); ok && n != "" {
			fullName = n
			parts := splitFirst(n)
			if parts != "" {
				display = parts
			}
		}
	}

	s.Jobs.Log(j.ID, "续跑：检查订阅状态…")
	if j.CheckoutID != "" {
		if st, err := c.GetCheckoutStatus(j.CheckoutID); err == nil && st != nil {
			_ = s.Jobs.Update(j.ID, func(x *jobs.Job) {
				x.Subscription = st.SubscriptionID
				x.Entitled = st.Entitled
				x.PaymentStatus = st.PaymentStatus
			})
			s.Jobs.Log(j.ID, fmt.Sprintf("checkout pay=%s sub=%s entitled=%v", st.PaymentStatus, st.SubscriptionID, st.Entitled))
		} else if err != nil {
			s.Jobs.Log(j.ID, "checkout 状态: "+err.Error())
		}
	}
	s.applyReadonlySubscriptionCheck(j.ID, c)

	s.Jobs.Log(j.ID, "续跑：完成 onboarding...")
	if err := c.FinishOnboarding(display, fullName); err != nil {
		s.Jobs.Log(j.ID, "onboarding 警告: "+err.Error())
	}

	s.Jobs.Log(j.ID, "续跑：同意 privacy…")
	if err := c.AcceptPrivacy(); err != nil {
		_ = s.Jobs.Update(j.ID, func(x *jobs.Job) {
			x.Phase = jobs.PhaseFailed
			x.LastError = "privacy: " + err.Error()
		})
		return fmt.Errorf("同意 privacy 失败: %w", err)
	}
	s.Jobs.Log(j.ID, "privacy 已同意")

	s.applyReadonlySubscriptionCheck(j.ID, c)

	// 续跑补记：主路径若因轮询失败未入库，此处在确认有订阅后写入
	jobID := j.ID
	proxyID := j.ProxyID
	if fresh := s.Jobs.Get(jobID); fresh != nil && (fresh.Subscription != "" || fresh.Entitled) && fresh.Billing != nil {
		if iban, _ := fresh.Billing["iban"].(string); strings.TrimSpace(iban) != "" {
			country, _ := fresh.Billing["country"].(string)
			if s.recordIBANSuccess(iban, first(country, "DE"), fresh.Email) {
				s.Jobs.Log(jobID, "IBAN 已写入复用库（续跑补记）")
			}
		}
	}

	_ = s.ProxyPool.MarkUsed(proxyID)
	_ = s.Jobs.Update(jobID, func(x *jobs.Job) {
		x.Phase = jobs.PhaseDone
		x.LastError = ""
	})
	s.Jobs.Log(jobID, "续跑完成（privacy → 可导出/推送）")

	return s.maybeAutoExport(jobID)
}

// maybeAutoExport：勾选自动导出/推送时执行；若本任务已有导出文件则跳过，避免重复 OAuth 换票写盘。
func (s *Server) maybeAutoExport(jobID string) error {
	cfg := s.Sub2Cfg.Get()
	if !cfg.AutoExport && !cfg.AutoExportSK && !cfg.AutoPush {
		return nil
	}
	j2 := s.Jobs.Get(jobID)
	if j2 == nil || j2.SessionKey == "" {
		return nil
	}
	if j2.Sub2JSONPath != "" && !cfg.AutoPush {
		s.Jobs.Log(jobID, "已有 OAuth JSON，跳过自动重复导出: "+j2.Sub2JSONPath)
		return nil
	}
	if _, err := s.exportPushJob(j2, cfg.AutoExport && j2.Sub2JSONPath == "", cfg.AutoExportSK, cfg.AutoPush); err != nil {
		s.Jobs.Log(jobID, "sub2 导出/推送失败: "+err.Error())
	}
	return nil
}

func splitFirst(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if i := strings.IndexByte(name, ' '); i > 0 {
		return name[:i]
	}
	return name
}

// handleJobCheckStatus 只读检查付款/订阅状态（不创建 checkout、不 confirm、不付款）。
func (s *Server) handleJobCheckStatus(w http.ResponseWriter, r *http.Request) {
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
		// 未指定则取最近一条有 sessionKey 的任务
		for _, it := range s.Jobs.List() {
			if it.SessionKey != "" {
				j = it
				break
			}
		}
	}
	if j == nil {
		writeErr(w, fmt.Errorf("没有可检查的任务（需已登录）"))
		return
	}
	if j.SessionKey == "" {
		writeErr(w, fmt.Errorf("任务尚未登录"))
		return
	}

	c, err := claude.NewWithOptions(claude.Options{
		SessionKey: j.SessionKey,
		ProxyURL:   j.ProxyURL,
		SkipWarmup: true,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	if j.OrgUUID != "" {
		c.OrgUUID = j.OrgUUID
	}
	if err := c.EnsureOrg(); err != nil {
		writeErr(w, fmt.Errorf("读取组织信息: %w", err))
		return
	}

	s.Jobs.Log(j.ID, "只读检查状态（不发起付款）...")
	out := map[string]any{"jobId": j.ID, "email": j.Email}

	if j.CheckoutID != "" {
		st, err := c.GetCheckoutStatus(j.CheckoutID)
		if err != nil {
			s.Jobs.Log(j.ID, "checkout 状态读取失败: "+err.Error())
			out["checkoutError"] = err.Error()
		} else {
			_ = s.Jobs.Update(j.ID, func(x *jobs.Job) {
				x.Subscription = st.SubscriptionID
				x.Entitled = st.Entitled
				x.PaymentStatus = st.PaymentStatus
			})
			subRec := "未创建"
			if st.SubscriptionCreated() {
				subRec = "已创建"
			}
			s.Jobs.Log(j.ID, "付款状态："+first(st.PaymentStatus, "-"))
			s.Jobs.Log(j.ID, "订阅记录："+subRec)
			if st.SubscriptionID != "" {
				s.Jobs.Log(j.ID, "subscriptionId="+st.SubscriptionID)
			}
			s.Jobs.Log(j.ID, fmt.Sprintf("checkout status=%s entitled=%v", st.Status, st.Entitled))
			if st.PaymentStatus == "unpaid" && st.SubscriptionCreated() {
				s.Jobs.Log(j.ID, "SEPA 是异步付款，请等待 Claude Billing/邮件更新，不要重复付款。")
			}
			out["checkout"] = st
		}
	} else {
		s.Jobs.Log(j.ID, "无 checkoutId，仅检查 subscription_details")
	}

	subSnap := s.applyReadonlySubscriptionCheck(j.ID, c)
	if subSnap != nil {
		out["subscriptionDetails"] = subSnap
	}

	out["job"] = s.Jobs.Get(j.ID)
	writeJSON(w, out)
}

// applyReadonlySubscriptionCheck 拉取 subscription_details 并写入任务字段。
func (s *Server) applyReadonlySubscriptionCheck(jobID string, c *claude.Client) *claude.SubscriptionDetails {
	s.Jobs.Log(jobID, "检查 subscription_details...")
	sub, err := c.GetSubscriptionDetails()
	if err != nil {
		s.Jobs.Log(jobID, "subscription_details: "+err.Error())
		return nil
	}
	payType := ""
	if sub.PaymentMethod != nil {
		payType = sub.PaymentMethod.Type
	}
	_ = s.Jobs.Update(jobID, func(x *jobs.Job) {
		x.SubStatus = sub.Status
		x.SubPayType = payType
	})
	s.Jobs.Log(jobID, fmt.Sprintf("订阅状态=%s payType=%s", first(sub.Status, "-"), first(payType, "-")))
	return sub
}
