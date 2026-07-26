package stripechk

import (
	"encoding/json"
	"fmt"
)

// PageSession 保存 init → tax_region → confirm 期间必须回传的会话字段。
type PageSession struct {
	StripeJSID         string
	ElementsSessionID  string
	InitChecksum       string
	CheckoutConfigID   string // init 响应 config_id
	ElementsConfigID   string // elements_session.config_id
	ExpectedAmount     int64
	Currency           string
}

func ParsePageSession(data []byte, stripeJSID string) *PageSession {
	s := &PageSession{StripeJSID: stripeJSID}
	if len(data) == 0 {
		return s
	}
	var m map[string]any
	if json.Unmarshal(data, &m) != nil {
		return s
	}
	s.InitChecksum = asString(m["init_checksum"])
	s.CheckoutConfigID = asString(m["config_id"])
	s.Currency = asString(m["currency"])

	if es, ok := m["elements_session"].(map[string]any); ok {
		s.ElementsSessionID = asString(es["session_id"])
		s.ElementsConfigID = asString(es["config_id"])
	}
	if s.ElementsSessionID == "" {
		if p, ok := m["server_built_elements_session_params"].(map[string]any); ok {
			s.ElementsSessionID = asString(p["session_id"])
		}
	}

	// 税后总额：优先 total_summary / invoice / elements_options
	for _, n := range []int64{
		asInt64(mapPath(m, "total_summary", "total")),
		asInt64(mapPath(m, "invoice", "total")),
		asInt64(mapPath(m, "invoice", "amount_due")),
		asInt64(mapPath(m, "elements_options", "amount")),
		asInt64(mapPath(m, "recurring_details", "total")),
		asInt64(mapPath(m, "server_built_elements_session_params", "deferred_intent", "amount")),
	} {
		if n > 0 {
			s.ExpectedAmount = n
			break
		}
	}
	return s
}

func (s *PageSession) Merge(next *PageSession) {
	if next == nil {
		return
	}
	if next.InitChecksum != "" {
		s.InitChecksum = next.InitChecksum
	}
	if next.ElementsSessionID != "" {
		s.ElementsSessionID = next.ElementsSessionID
	}
	if next.CheckoutConfigID != "" {
		s.CheckoutConfigID = next.CheckoutConfigID
	}
	if next.ElementsConfigID != "" {
		s.ElementsConfigID = next.ElementsConfigID
	}
	if next.ExpectedAmount > 0 {
		s.ExpectedAmount = next.ExpectedAmount
	}
	if next.Currency != "" {
		s.Currency = next.Currency
	}
	if next.StripeJSID != "" {
		s.StripeJSID = next.StripeJSID
	}
}

func (s *PageSession) Summary() string {
	if s == nil {
		return "-"
	}
	return fmt.Sprintf("amount=%d currency=%s checksum=%s elems=%s",
		s.ExpectedAmount, firstNonEmpty(s.Currency, "-"),
		trimID(s.InitChecksum, 8), trimID(s.ElementsSessionID, 24))
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	default:
		s := fmt.Sprint(t)
		if s == "<nil>" {
			return ""
		}
		return s
	}
}

func asInt64(v any) int64 {
	if v == nil {
		return 0
	}
	switch t := v.(type) {
	case float64:
		return int64(t)
	case json.Number:
		n, _ := t.Int64()
		return n
	case int64:
		return t
	case int:
		return int64(t)
	default:
		var n int64
		_, _ = fmt.Sscan(fmt.Sprint(t), &n)
		return n
	}
}

func mapPath(m map[string]any, keys ...string) any {
	var cur any = m
	for _, k := range keys {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = obj[k]
	}
	return cur
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func trimID(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
