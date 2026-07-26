package claude

// 登录协议（每个账号独立会话，单次走完）：
//
//	GET  /api/auth/login_methods?email=...&source=claude-ai
//	POST /api/auth/send_magic_link
//	     body: {utc_offset, email_address, login_intent:null, locale, oauth_client_id:null, return_to, source:"claude"}
//	     Set-Cookie: pendingLogin=true
//	POST /api/auth/verify_magic_link
//	     主路径（Outlook 邮件）：credentials.method=nonce + nonce + encoded_email_address + email_address
//	     备用（HAR 数字码）：credentials.method=code + email_address + code
//	     Set-Cookie: sessionKey=...
//
// 说明：nonce 路径实测可不带 Arkose/hCaptcha；code 路径 HAR 里常带二者。

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"time"
)

type LoginMethodsResp struct {
	Methods []string `json:"methods"`
}

type SendMagicLinkResp struct {
	Sent bool `json:"sent"`
}

type VerifyMagicLinkResp struct {
	Success bool `json:"success"`
	Account struct {
		UUID         string `json:"uuid"`
		EmailAddress string `json:"email_address"`
		Memberships  []struct {
			Organization struct {
				UUID string `json:"uuid"`
				Name string `json:"name"`
			} `json:"organization"`
		} `json:"memberships"`
	} `json:"account"`
}

type VerifyOptions struct {
	ArkoseToken   string
	HCaptchaToken string
}

func (c *Client) LoginMethods(email string) (*LoginMethodsResp, error) {
	var out LoginMethodsResp
	path := "/api/auth/login_methods?email=" + url.QueryEscape(email) + "&source=claude-ai"
	if err := c.doJSON("GET", path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) SendMagicLink(email, returnTo string) error {
	if returnTo == "" {
		returnTo = "/onboarding?"
	}
	// 对齐 HAR：显式 null 字段 + source=claude
	_, offset := time.Now().Zone()
	utcOffset := -offset / 60 // HAR 用分钟偏移，东八区为 -480
	req := map[string]any{
		"utc_offset":      utcOffset,
		"email_address":   email,
		"login_intent":    nil,
		"locale":          "en-US",
		"oauth_client_id": nil,
		"return_to":       returnTo,
		"source":          "claude",
	}
	var out SendMagicLinkResp
	if err := c.doJSON("POST", "/api/auth/send_magic_link", req, &out); err != nil {
		return err
	}
	if !out.Sent {
		return fmt.Errorf("magic link 未发送成功")
	}
	// HAR：Set-Cookie pendingLogin=true；显式写入，避免 jar 丢 Domain=.claude.ai
	c.TLS.EnsurePendingLogin()
	return nil
}

// VerifyMagicLink 验证 6 位数字码（method=code，对齐 HAR）。
func (c *Client) VerifyMagicLink(email, code string) (*VerifyMagicLinkResp, error) {
	return c.VerifyMagicLinkOpt(email, code, VerifyOptions{})
}

func (c *Client) VerifyMagicLinkOpt(email, code string, opt VerifyOptions) (*VerifyMagicLinkResp, error) {
	req := map[string]any{
		"credentials": map[string]any{
			"method":        "code",
			"email_address": email,
			"code":          code,
		},
		"locale":          "en-US",
		"oauth_client_id": nil,
		"source":          "claude",
	}
	if opt.ArkoseToken != "" {
		req["arkose_session_token"] = opt.ArkoseToken
	}
	if opt.HCaptchaToken != "" {
		req["client_attestation"] = map[string]any{
			"hcaptcha_token": opt.HCaptchaToken,
		}
	}
	return c.finishVerify(req)
}

// VerifyMagicLinkNonce 用邮件 magic-link 中的 nonce 登录（method=nonce）。
// encodedEmail 为空时按 email 做标准 base64。
func (c *Client) VerifyMagicLinkNonce(email, nonce, encodedEmail string) (*VerifyMagicLinkResp, error) {
	email = strings.TrimSpace(email)
	nonce = strings.TrimSpace(nonce)
	if email == "" || nonce == "" {
		return nil, fmt.Errorf("nonce 登录缺少 email/nonce")
	}
	if encodedEmail == "" {
		encodedEmail = base64.StdEncoding.EncodeToString([]byte(email))
	}
	req := map[string]any{
		"credentials": map[string]any{
			"method":                 "nonce",
			"email_address":          email,
			"nonce":                  nonce,
			"encoded_email_address": encodedEmail,
		},
		"locale":          "en-US",
		"oauth_client_id": nil,
		"source":          "claude",
	}
	return c.finishVerify(req)
}

func (c *Client) finishVerify(req map[string]any) (*VerifyMagicLinkResp, error) {
	c.TLS.EnsurePendingLogin()
	var out VerifyMagicLinkResp
	if err := c.doJSON("POST", "/api/auth/verify_magic_link", req, &out); err != nil {
		return nil, err
	}
	if !out.Success {
		return nil, fmt.Errorf("验证失败")
	}
	c.Email = out.Account.EmailAddress
	c.AccountUUID = out.Account.UUID
	if len(out.Account.Memberships) > 0 {
		c.OrgUUID = out.Account.Memberships[0].Organization.UUID
	}
	if sk := c.TLS.GetCookie("sessionKey"); sk != "" {
		c.SessionKey = sk
	}
	return &out, nil
}
