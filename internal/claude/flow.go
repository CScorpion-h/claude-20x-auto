package claude

import (
	"fmt"
	"time"

	"github.com/claude-20max-auto/claude-sepa/internal/stripechk"
)

// RunSEPACheckout 纯协议版 Max SEPA 结账全流程。
func (c *Client) RunSEPACheckout(opt CheckoutOptions) (*CheckoutResult, error) {
	logf := opt.Log
	if logf == nil {
		logf = func(string) {}
	}

	if opt.IBAN == "" {
		return nil, fmt.Errorf("缺少 IBAN")
	}
	if opt.Address.Name == "" || opt.Address.Country == "" || opt.Address.Line1 == "" {
		return nil, fmt.Errorf("账单地址不完整（需要 name/country/line1）")
	}
	if opt.Address.Email == "" {
		if err := c.EnsureOrg(); err == nil && c.Email != "" {
			opt.Address.Email = c.Email
		}
	}
	if opt.Address.Email == "" {
		return nil, fmt.Errorf("缺少账单邮箱")
	}

	logf("创建 checkout_session…")
	created, err := c.CreateSEPACheckout(opt)
	if err != nil {
		return nil, fmt.Errorf("创建 checkout_session: %w", err)
	}
	logf("checkout_session=" + created.SessionID)

	pk := opt.StripePublishableKey
	if pk == "" {
		pk = StripePKLive
	}
	addr := stripechk.BillingDetails{
		Name:       opt.Address.Name,
		Email:      opt.Address.Email,
		Line1:      opt.Address.Line1,
		Line2:      opt.Address.Line2,
		City:       opt.Address.City,
		State:      opt.Address.State,
		PostalCode: opt.Address.PostalCode,
		Country:    opt.Address.Country,
	}

	sc := c.newStripeClient(pk)
	logf("Stripe init（同 TLS/代理会话）…")
	initBody, pageSess, err := sc.Init(created.SessionID)
	if err != nil {
		return nil, fmt.Errorf("stripe init: %w", err)
	}
	logf("Stripe init OK: " + stripechk.SummarizePaymentPage(initBody) + " · " + pageSess.Summary())

	logf("Stripe update tax_region…")
	taxBody, err := sc.UpdateTaxRegion(created.SessionID, addr, pageSess)
	if err != nil {
		return nil, fmt.Errorf("stripe update tax_region: %w", err)
	}
	logf("tax_region OK: " + stripechk.SummarizePaymentPage(taxBody) + " · " + pageSess.Summary())

	fallback := int64(0)
	if created.PriceMinorUnitsBase != nil && *created.PriceMinorUnitsBase > 0 {
		fallback = *created.PriceMinorUnitsBase
	} else if created.PriceMinorUnitsUSD != nil && *created.PriceMinorUnitsUSD > 0 {
		fallback = *created.PriceMinorUnitsUSD
	}
	expected := fallback
	if pageSess != nil && pageSess.ExpectedAmount > 0 {
		expected = pageSess.ExpectedAmount
	}
	logf(fmt.Sprintf("Stripe confirm SEPA（expected_amount=%d 含税优先，fallback=%d，checksum=%v）…",
		expected, fallback, pageSess != nil && pageSess.InitChecksum != ""))

	confBody, err := sc.ConfirmSEPA(created.SessionID, opt.IBAN, addr, pageSess, fallback)
	if err != nil {
		return nil, fmt.Errorf("stripe confirm sepa: %w", err)
	}
	logf("confirm OK: " + stripechk.SummarizePaymentPage(confBody))

	logf("Approve checkout…")
	appr, err := c.ApproveCheckout(created.SessionID)
	if err != nil {
		return nil, fmt.Errorf("approve: %w", err)
	}
	if appr != nil {
		logf(fmt.Sprintf("approve resp: type=%s msg=%s", appr.Type, appr.Message))
	}
	if st0, err0 := c.GetCheckoutStatus(created.SessionID); err0 == nil && st0 != nil {
		logf(fmt.Sprintf("approve 后状态: status=%s pay=%s sub=%s entitled=%v",
			st0.Status, st0.PaymentStatus, st0.SubscriptionID, st0.Entitled))
	}

	logf("轮询订阅提交结果…")
	st, err := c.WaitSEPASubmit(created.SessionID, opt.PollInterval, opt.PollTimeout)
	result := &CheckoutResult{
		SessionID:    created.SessionID,
		ClientSecret: created.ClientSecret,
		Status:       st,
		BaseCurrency: created.BaseCurrency,
	}
	if err != nil {
		if sub, subErr := c.GetSubscriptionDetails(); subErr == nil && subHasRecord(sub) {
			if st == nil {
				st = &CheckoutStatusResp{PaymentStatus: "unpaid"}
			}
			if st.PaymentStatus == "" {
				st.PaymentStatus = "unpaid"
			}
			result.Status = st
			result.SEPAPending = !st.Entitled
			logf("轮询超时但 subscription_details 已有记录，按成功继续")
			return result, nil
		}
		return result, err
	}
	if st != nil && st.SubscriptionCreated() && !st.Entitled {
		result.SEPAPending = true
	}
	if st != nil && st.PaymentStatus == "unpaid" && !st.Entitled {
		result.SEPAPending = true
	}
	return result, nil
}

func DefaultPoll() (time.Duration, time.Duration) {
	return 3 * time.Second, 90 * time.Second
}

func subHasRecord(sub *SubscriptionDetails) bool {
	if sub == nil {
		return false
	}
	if sub.Status != "" {
		return true
	}
	if sub.PaymentMethod != nil {
		return true
	}
	return sub.BillingInterval != "" || sub.Currency != ""
}
