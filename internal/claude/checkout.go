package claude

import (
	"fmt"
	"strings"
	"time"
)

func isTransientNetErr(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, p := range []string{
		"eof",
		"connection reset",
		"connection refused",
		"broken pipe",
		"i/o timeout",
		"timeout",
		"tls handshake timeout",
		"use of closed network connection",
		"temporary failure",
		"server misbehaving",
	} {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

type CreateCheckoutReq struct {
	Plan               string   `json:"plan"`
	BillingInterval    string   `json:"billingInterval"`
	IPCountryHint      string   `json:"ipCountryHint"`
	ReferralCode       *string  `json:"referralCode"`
	ReferralSource     *string  `json:"referralSource"`
	ReturnURL          string   `json:"returnUrl"`
	PaymentMethodTypes []string `json:"paymentMethodTypes"`
	UIMode             string   `json:"uiMode"`
}

type CreateCheckoutResp struct {
	ClientSecret         string `json:"clientSecret"`
	SessionID            string `json:"sessionId"`
	StripeAccountRegion  string `json:"stripeAccountRegion"`
	BaseCurrency         string `json:"baseCurrency"`
	PriceMinorUnitsBase  *int64 `json:"priceMinorUnitsBase"`
	PriceMinorUnitsUSD   *int64 `json:"priceMinorUnitsUsd"`
}

type CheckoutStatusResp struct {
	Status         string `json:"status"`
	PaymentStatus  string `json:"paymentStatus"`
	SubscriptionID string `json:"subscriptionId"`
	Plan           string `json:"plan"`
	Entitled       bool   `json:"entitled"`
}

type ApproveResp struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type FinalizeResp struct {
	Type  string `json:"type"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

type BillingAddress struct {
	Name       string
	Email      string
	Line1      string
	Line2      string
	City       string
	State      string
	PostalCode string
	Country    string
}

type CheckoutOptions struct {
	Plan                 string
	BillingInterval      string
	IPCountryHint        string
	ReturnURL            string
	IBAN                 string
	Address              BillingAddress
	StripePublishableKey string
	PollInterval         time.Duration
	PollTimeout          time.Duration
	Log                  func(string) // 可选步骤日志
}

type CheckoutResult struct {
	SessionID    string              `json:"sessionId"`
	ClientSecret string              `json:"clientSecret"`
	Status       *CheckoutStatusResp `json:"status"`
	BaseCurrency string              `json:"baseCurrency"`
	// SEPAPending 表示订阅已创建、付款仍异步（paymentStatus 常为 unpaid）。
	SEPAPending bool `json:"sepaPending,omitempty"`
}

// SubscriptionCreated 对齐扩展：有订阅 ID 即视为订阅记录已创建。
func (st *CheckoutStatusResp) SubscriptionCreated() bool {
	return st != nil && strings.TrimSpace(st.SubscriptionID) != ""
}

// SEPASubmitOK 对齐扩展处理结果：entitled，或订阅已创建（即便 unpaid）。
func (st *CheckoutStatusResp) SEPASubmitOK() bool {
	if st == nil {
		return false
	}
	if st.Entitled {
		return true
	}
	return st.SubscriptionCreated()
}

func (c *Client) CreateSEPACheckout(opt CheckoutOptions) (*CreateCheckoutResp, error) {
	if err := c.EnsureOrg(); err != nil {
		return nil, err
	}
	if opt.Plan == "" {
		opt.Plan = "max_20x"
	}
	if opt.BillingInterval == "" {
		opt.BillingInterval = "monthly"
	}
	if opt.IPCountryHint == "" {
		opt.IPCountryHint = opt.Address.Country
	}
	if opt.IPCountryHint == "" {
		opt.IPCountryHint = "DE"
	}
	if opt.ReturnURL == "" {
		opt.ReturnURL = fmt.Sprintf("%s/settings/billing?action=subscribe&redirect_status=succeeded&plan=%s", BaseURL, opt.Plan)
	}

	req := CreateCheckoutReq{
		Plan:               opt.Plan,
		BillingInterval:    opt.BillingInterval,
		IPCountryHint:      opt.IPCountryHint,
		ReturnURL:          opt.ReturnURL,
		PaymentMethodTypes: []string{"sepa_debit"},
		UIMode:             "custom",
	}
	var out CreateCheckoutResp
	path := fmt.Sprintf("/api/organizations/%s/subscription/checkout_session", c.OrgUUID)
	if err := c.doJSON("POST", path, req, &out); err != nil {
		return nil, err
	}
	if out.SessionID == "" || out.ClientSecret == "" {
		return nil, fmt.Errorf("checkout_session 响应缺少 sessionId/clientSecret")
	}
	return &out, nil
}

func (c *Client) ApproveCheckout(sessionID string) (*ApproveResp, error) {
	var out ApproveResp
	path := fmt.Sprintf("/api/organizations/%s/subscription/checkout_session/%s/approve", c.OrgUUID, sessionID)
	if err := c.doJSON("POST", path, map[string]any{}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) FinalizeCheckout(sessionID string) (*FinalizeResp, error) {
	var out FinalizeResp
	path := fmt.Sprintf("/api/organizations/%s/subscription/checkout_session/%s/finalize", c.OrgUUID, sessionID)
	// finalize 在 processing 时会 400，这里用宽松读取
	err := c.doJSON("POST", path, map[string]any{}, &out)
	if err != nil {
		// 仍返回解析不到的错误给上层判断
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetCheckoutStatus(sessionID string) (*CheckoutStatusResp, error) {
	if err := c.EnsureOrg(); err != nil {
		return nil, err
	}
	var out CheckoutStatusResp
	path := fmt.Sprintf("/api/organizations/%s/subscription/checkout_session/%s", c.OrgUUID, sessionID)
	if err := c.doJSON("GET", path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// WaitEntitled 兼容旧名：实际等待「提交成功」（订阅已创建或已 entitled）。
// SEPA 异步时 paymentStatus 可为 unpaid，只要 subscriptionId 出现即成功，不要求 entitled。
func (c *Client) WaitEntitled(sessionID string, interval, timeout time.Duration) (*CheckoutStatusResp, error) {
	return c.WaitSEPASubmit(sessionID, interval, timeout)
}

// WaitSEPASubmit 轮询至订阅记录创建 / entitled，或超时。
func (c *Client) WaitSEPASubmit(sessionID string, interval, timeout time.Duration) (*CheckoutStatusResp, error) {
	if interval <= 0 {
		interval = 3 * time.Second
	}
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	deadline := time.Now().Add(timeout)
	var last *CheckoutStatusResp
	var lastErr error
	for time.Now().Before(deadline) {
		_, _ = c.FinalizeCheckout(sessionID)

		st, err := c.GetCheckoutStatus(sessionID)
		if err != nil {
			lastErr = err
			// EOF / 断连：sticky 隧道抖动，继续重试，勿立刻失败
			if isTransientNetErr(err) {
				time.Sleep(interval)
				continue
			}
			return last, err
		}
		lastErr = nil
		last = st
		if st.SEPASubmitOK() {
			return st, nil
		}
		time.Sleep(interval)
	}
	if last == nil {
		if lastErr != nil {
			return nil, fmt.Errorf("轮询超时且无状态: %w", lastErr)
		}
		return nil, fmt.Errorf("轮询超时且无状态")
	}
	// 超时前最后一帧若已有订阅，仍算成功（JS 异步路径）
	if last.SEPASubmitOK() {
		return last, nil
	}
	return last, fmt.Errorf("轮询超时: status=%s paymentStatus=%s subscriptionId=%s entitled=%v",
		last.Status, last.PaymentStatus, last.SubscriptionID, last.Entitled)
}
