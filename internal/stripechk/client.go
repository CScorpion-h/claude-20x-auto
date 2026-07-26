package stripechk

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/claude-20max-auto/claude-sepa/internal/proxyutil"
	"github.com/google/uuid"
)

const (
	APIBase = "https://api.stripe.com"
	Version = "2026-03-25.dahlia; checkout_manual_approval_preview=v1; checkout_server_update_beta=v1"
)

// Poster 发送 Stripe form POST，返回 body。用于复用 Claude TLS 客户端（同一 sticky 代理会话）。
type Poster func(path string, values url.Values) ([]byte, error)

type Client struct {
	HTTP   *http.Client
	PubKey string
	Post   Poster
}

func New(pubKey string) *Client {
	c, _ := NewWithProxy(pubKey, "")
	return c
}

func NewWithProxy(pubKey, proxyURL string) (*Client, error) {
	httpClient, err := proxyutil.NewHTTPClient(proxyURL, 60*time.Second, nil)
	if err != nil {
		return nil, err
	}
	return &Client{HTTP: httpClient, PubKey: pubKey}, nil
}

// NewWithPoster 推荐：经 Claude 同客户端发 Stripe，避免二次 SOCKS 鉴权。
func NewWithPoster(pubKey string, post Poster) *Client {
	return &Client{PubKey: pubKey, Post: post}
}

type BillingDetails struct {
	Name       string
	Email      string
	Line1      string
	Line2      string
	City       string
	State      string
	PostalCode string
	Country    string
}

func (c *Client) postForm(path string, values url.Values) ([]byte, error) {
	if values == nil {
		values = url.Values{}
	}
	values.Set("key", c.PubKey)
	values.Set("_stripe_version", Version)

	if c.Post != nil {
		data, err := c.Post(path, values)
		if err != nil {
			return nil, err
		}
		if err := stripeBodyErr(data); err != nil {
			return data, err
		}
		return data, nil
	}
	if c.HTTP == nil {
		return nil, fmt.Errorf("stripe client 未配置 HTTP/Poster")
	}

	req, err := http.NewRequest(http.MethodPost, APIBase+path, strings.NewReader(values.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", "https://js.stripe.com")
	req.Header.Set("Referer", "https://js.stripe.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/138.0.0.0 Safari/537.36")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("stripe %s -> HTTP %d: %s", path, resp.StatusCode, trim(string(data), 800))
	}
	return data, nil
}

func (c *Client) Init(sessionID string) ([]byte, *PageSession, error) {
	stripeJSID := uuid.NewString()
	v := url.Values{}
	v.Set("browser_locale", "de-DE")
	v.Set("browser_timezone", "Europe/Berlin")
	v.Set("elements_session_client[client_betas][0]", "custom_checkout_manual_approval_1")
	v.Set("elements_session_client[client_betas][1]", "custom_checkout_server_updates_1")
	v.Set("elements_session_client[client_betas][2]", "custom_checkout_tax_id_1")
	v.Set("elements_session_client[elements_init_source]", "custom_checkout")
	v.Set("elements_session_client[referrer_host]", "claude.ai")
	v.Set("elements_session_client[stripe_js_id]", stripeJSID)
	v.Set("elements_session_client[locale]", "de")
	v.Set("elements_session_client[is_aggregation_expected]", "true")
	v.Set("elements_options_client[saved_payment_method][enable_save]", "auto")
	v.Set("elements_options_client[saved_payment_method][enable_redisplay]", "auto")
	v.Set("adaptive_pricing[allowed]", "true")
	body, err := c.postForm("/v1/payment_pages/"+sessionID+"/init", v)
	if err != nil {
		return nil, nil, err
	}
	sess := ParsePageSession(body, stripeJSID)
	return body, sess, nil
}

func (c *Client) UpdateTaxRegion(sessionID string, addr BillingDetails, sess *PageSession) ([]byte, error) {
	v := url.Values{}
	v.Set("tax_region[country]", addr.Country)
	if addr.Line1 != "" {
		v.Set("tax_region[line1]", addr.Line1)
	}
	if addr.Line2 != "" {
		v.Set("tax_region[line2]", addr.Line2)
	}
	if addr.City != "" {
		v.Set("tax_region[city]", addr.City)
	}
	if addr.PostalCode != "" {
		v.Set("tax_region[postal_code]", addr.PostalCode)
	}
	if addr.State != "" {
		v.Set("tax_region[state]", addr.State)
	}
	c.applyElementsSession(v, sess)
	v.Set("elements_options_client[saved_payment_method][enable_save]", "auto")
	v.Set("elements_options_client[saved_payment_method][enable_redisplay]", "auto")
	body, err := c.postForm("/v1/payment_pages/"+sessionID, v)
	if err != nil {
		return nil, err
	}
	if sess != nil {
		sess.Merge(ParsePageSession(body, sess.StripeJSID))
	}
	return body, nil
}

func (c *Client) ConfirmSEPA(sessionID, iban string, addr BillingDetails, sess *PageSession, fallbackAmount int64) ([]byte, error) {
	iban = strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(iban)), " ", "")
	expectedAmount := fallbackAmount
	if sess != nil && sess.ExpectedAmount > 0 {
		expectedAmount = sess.ExpectedAmount
	}
	if expectedAmount <= 0 {
		// HAR：DE max_20x monthly 税后约 21420（分）
		expectedAmount = 21420
	}
	stripeJSID := uuid.NewString()
	elemsID := ""
	checksum := ""
	checkoutCfg := ""
	elemsCfg := ""
	if sess != nil {
		if sess.StripeJSID != "" {
			stripeJSID = sess.StripeJSID
		}
		elemsID = sess.ElementsSessionID
		checksum = sess.InitChecksum
		checkoutCfg = sess.CheckoutConfigID
		elemsCfg = sess.ElementsConfigID
	}

	v := url.Values{}
	v.Set("guid", uuid.NewString())
	v.Set("muid", uuid.NewString())
	v.Set("sid", uuid.NewString())
	v.Set("payment_method_data[type]", "sepa_debit")
	v.Set("payment_method_data[sepa_debit][iban]", iban)
	v.Set("payment_method_data[billing_details][name]", addr.Name)
	v.Set("payment_method_data[billing_details][email]", addr.Email)
	v.Set("payment_method_data[billing_details][address][line1]", addr.Line1)
	if addr.Line2 != "" {
		v.Set("payment_method_data[billing_details][address][line2]", addr.Line2)
	}
	v.Set("payment_method_data[billing_details][address][city]", addr.City)
	if addr.State != "" {
		v.Set("payment_method_data[billing_details][address][state]", addr.State)
	}
	v.Set("payment_method_data[billing_details][address][postal_code]", addr.PostalCode)
	v.Set("payment_method_data[billing_details][address][country]", addr.Country)
	v.Set("payment_method_data[allow_redisplay]", "limited")
	v.Set("payment_method_data[referrer]", "https://claude.ai")
	v.Set("payment_method_data[payment_user_agent]", "stripe.js/b6feaa70de; stripe-js-v3/b6feaa70de; payment-element; deferred-intent")
	v.Set("payment_method_data[time_on_page]", "120000")

	// 顶层 + payment_method_data 内各一份 attribution（对齐 HAR）
	setAttribution := func(prefix string) {
		v.Set(prefix+"[checkout_session_id]", sessionID)
		v.Set(prefix+"[client_session_id]", stripeJSID)
		v.Set(prefix+"[merchant_integration_source]", "checkout")
		v.Set(prefix+"[merchant_integration_subtype]", "payment-element")
		v.Set(prefix+"[merchant_integration_version]", "custom")
		v.Set(prefix+"[payment_intent_creation_flow]", "deferred")
		v.Set(prefix+"[payment_method_selection_flow]", "merchant_specified")
		v.Set(prefix+"[merchant_integration_additional_elements][0]", "address")
		v.Set(prefix+"[merchant_integration_additional_elements][1]", "payment")
		if elemsID != "" {
			v.Set(prefix+"[elements_session_id]", elemsID)
		}
		if elemsCfg != "" {
			v.Set(prefix+"[elements_session_config_id]", elemsCfg)
		}
		if checkoutCfg != "" {
			v.Set(prefix+"[checkout_config_id]", checkoutCfg)
		}
	}
	setAttribution("client_attribution_metadata")
	// payment_method_data 内 source 在 HAR 为 elements / version 2021
	v.Set("payment_method_data[client_attribution_metadata][checkout_session_id]", sessionID)
	v.Set("payment_method_data[client_attribution_metadata][client_session_id]", stripeJSID)
	v.Set("payment_method_data[client_attribution_metadata][merchant_integration_source]", "elements")
	v.Set("payment_method_data[client_attribution_metadata][merchant_integration_subtype]", "payment-element")
	v.Set("payment_method_data[client_attribution_metadata][merchant_integration_version]", "2021")
	v.Set("payment_method_data[client_attribution_metadata][payment_intent_creation_flow]", "deferred")
	v.Set("payment_method_data[client_attribution_metadata][payment_method_selection_flow]", "merchant_specified")
	v.Set("payment_method_data[client_attribution_metadata][merchant_integration_additional_elements][0]", "address")
	v.Set("payment_method_data[client_attribution_metadata][merchant_integration_additional_elements][1]", "payment")
	if elemsID != "" {
		v.Set("payment_method_data[client_attribution_metadata][elements_session_id]", elemsID)
	}
	if elemsCfg != "" {
		v.Set("payment_method_data[client_attribution_metadata][elements_session_config_id]", elemsCfg)
	}
	if checkoutCfg != "" {
		v.Set("payment_method_data[client_attribution_metadata][checkout_config_id]", checkoutCfg)
	}

	c.applyElementsSession(v, sess)
	v.Set("elements_options_client[saved_payment_method][enable_save]", "auto")
	v.Set("elements_options_client[saved_payment_method][enable_redisplay]", "auto")
	if checksum != "" {
		v.Set("init_checksum", checksum)
	}
	v.Set("expected_amount", fmt.Sprintf("%d", expectedAmount))
	v.Set("expected_payment_method_type", "sepa_debit")
	v.Set("return_url", "https://claude.ai/settings/billing?action=subscribe&redirect_status=succeeded&plan=max_20x")

	return c.postForm("/v1/payment_pages/"+sessionID+"/confirm", v)
}

func (c *Client) applyElementsSession(v url.Values, sess *PageSession) {
	v.Set("elements_session_client[client_betas][0]", "custom_checkout_manual_approval_1")
	v.Set("elements_session_client[client_betas][1]", "custom_checkout_server_updates_1")
	v.Set("elements_session_client[client_betas][2]", "custom_checkout_tax_id_1")
	v.Set("elements_session_client[elements_init_source]", "custom_checkout")
	v.Set("elements_session_client[referrer_host]", "claude.ai")
	v.Set("elements_session_client[locale]", "de")
	v.Set("elements_session_client[is_aggregation_expected]", "true")
	if sess != nil && sess.StripeJSID != "" {
		v.Set("elements_session_client[stripe_js_id]", sess.StripeJSID)
	} else {
		v.Set("elements_session_client[stripe_js_id]", uuid.NewString())
	}
	if sess != nil && sess.ElementsSessionID != "" {
		v.Set("elements_session_client[session_id]", sess.ElementsSessionID)
	}
}

func trim(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// stripeBodyErr 解析 HTTP 200 但业务失败的 Stripe JSON。
func stripeBodyErr(data []byte) error {
	if len(data) == 0 || data[0] != '{' {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil
	}
	if errObj, ok := m["error"].(map[string]any); ok {
		msg := fmt.Sprint(errObj["message"])
		code := fmt.Sprint(errObj["code"])
		if msg != "" && msg != "<nil>" {
			if code != "" && code != "<nil>" {
				return fmt.Errorf("stripe error %s: %s", code, msg)
			}
			return fmt.Errorf("stripe error: %s", msg)
		}
	}
	return nil
}

// SummarizePaymentPage 从 init/confirm 响应提取关键状态字段。
func SummarizePaymentPage(data []byte) string {
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return trim(string(data), 160)
	}
	parts := []string{}
	for _, k := range []string{"status", "payment_status", "mode", "id"} {
		if v, ok := m[k]; ok && v != nil {
			parts = append(parts, fmt.Sprintf("%s=%v", k, v))
		}
	}
	if si, ok := m["setup_intent"].(map[string]any); ok {
		parts = append(parts, fmt.Sprintf("setup_intent.status=%v", si["status"]))
	}
	if pi, ok := m["payment_intent"].(map[string]any); ok {
		parts = append(parts, fmt.Sprintf("payment_intent.status=%v", pi["status"]))
	}
	if len(parts) == 0 {
		return trim(string(data), 160)
	}
	return strings.Join(parts, " ")
}
