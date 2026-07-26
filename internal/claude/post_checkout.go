package claude

import "fmt"

// GrovePrivacyExperienceUUID 对齐 accept_.har 中 Grove / privacy 弹窗的 experience。
const GrovePrivacyExperienceUUID = "4a7350a0-1189-43e5-8237-7dfcef95b54c"

type SubscriptionDetails struct {
	Status          string `json:"status"`
	BillingInterval string `json:"billing_interval"`
	Currency        string `json:"currency"`
	NextChargeDate  string `json:"next_charge_date"`
	PaymentPausedUntil any `json:"payment_paused_until"`
	PaymentMethod   *struct {
		Type    string  `json:"type"`
		Brand   *string `json:"brand"`
		Country *string `json:"country"`
		Last4   *string `json:"last4"`
	} `json:"payment_method"`
}

// FinishOnboarding 对齐 after.har：写入显示名并标记 onboarding 完成。
// privacy / grove 同意单独走 AcceptPrivacy（accept_.har）。
func (c *Client) FinishOnboarding(displayName, fullName string) error {
	if err := c.EnsureOrg(); err != nil {
		return err
	}
	if displayName == "" {
		displayName = "User"
	}
	if fullName == "" {
		fullName = displayName
	}
	if err := c.doJSON("PUT", "/api/account", map[string]any{
		"display_name": displayName,
		"full_name":    fullName,
	}, nil); err != nil {
		return fmt.Errorf("put account: %w", err)
	}
	_ = c.doJSON("PUT", "/api/account_profile", map[string]any{
		"work_function": "Other",
	}, nil)
	if err := c.doJSON("PATCH", "/api/account/settings", map[string]any{
		"has_finished_claudeai_onboarding": true,
		"work_function":                    "Other",
	}, nil); err != nil {
		return fmt.Errorf("patch settings: %w", err)
	}
	return nil
}

// AcceptPrivacy 对齐 accept_.har：付款后同意 Grove / privacy。
// 1) PATCH /api/account/settings {"grove_enabled":true}
// 2) POST .../experiences/track shown → dismissed
func (c *Client) AcceptPrivacy() error {
	if err := c.EnsureOrg(); err != nil {
		return err
	}
	if err := c.doJSON("PATCH", "/api/account/settings", map[string]any{
		"grove_enabled": true,
	}, nil); err != nil {
		return fmt.Errorf("accept privacy (grove_enabled): %w", err)
	}
	trackPath := fmt.Sprintf("/api/organizations/%s/experiences/track", c.OrgUUID)
	_ = c.doJSON("POST", trackPath, map[string]any{
		"experience_uuid": GrovePrivacyExperienceUUID,
		"action":          "shown",
		"metadata":        map[string]any{"enabled": true},
	}, nil)
	_ = c.doJSON("POST", trackPath, map[string]any{
		"experience_uuid": GrovePrivacyExperienceUUID,
		"action":          "dismissed",
		"metadata":        map[string]any{"enabled": true},
	}, nil)
	return nil
}

func (c *Client) GetSubscriptionDetails() (*SubscriptionDetails, error) {
	if err := c.EnsureOrg(); err != nil {
		return nil, err
	}
	var out SubscriptionDetails
	path := fmt.Sprintf("/api/organizations/%s/subscription_details?cached=true", c.OrgUUID)
	if err := c.doJSON("GET", path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
