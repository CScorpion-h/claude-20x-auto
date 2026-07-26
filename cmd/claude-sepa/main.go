package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/claude-20max-auto/claude-sepa/internal/billingrand"
	"github.com/claude-20max-auto/claude-sepa/internal/claude"
	"github.com/claude-20max-auto/claude-sepa/internal/sub2"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch cmd {
	case "send-code":
		err = cmdSendCode(args)
	case "verify":
		err = cmdVerify(args)
	case "bootstrap":
		err = cmdBootstrap(args)
	case "checkout":
		err = cmdCheckout(args)
	case "status":
		err = cmdStatus(args)
	case "export-sub2json":
		err = cmdExportSub2JSON(args)
	case "upload-sub2api":
		err = cmdUploadSub2API(args)
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "未知命令: %s\n\n", cmd)
		printUsage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `claude-sepa — Claude Max SEPA 纯协议工具 + sub2json 导出

用法:
  claude-sepa send-code --email <email>
  claude-sepa verify --email <email> --code <6位码>
  claude-sepa bootstrap --session-key <sk-ant-sid...>
  claude-sepa checkout --session-key <sk> [--country DE]
      # 默认全自动：随机账单 + randomiban IBAN；也可手动覆盖字段
  claude-sepa status --session-key <sk> --session-id <cs_live_...>
  claude-sepa export-sub2json --session-key <sk> [-o account.json] \
      [--sub2-url <url> --sub2-key <key>]
  claude-sepa upload-sub2api --session-key <sk> --sub2-url <url> --sub2-key <key> \
      [-o account.json]

说明:
  - checkout: 创建 sepa_debit checkout → Stripe confirm → approve/finalize → 轮询 entitled
  - export-sub2json: 导出可导入 sub2api 的账号 JSON；若提供 sub2-url/key 会先走 cookie-auth 丰富 credentials
  - upload-sub2api: cookie-auth + 创建账号，并可选把同一份 JSON 落盘
`)
}

func cmdSendCode(args []string) error {
	fs := flag.NewFlagSet("send-code", flag.ExitOnError)
	email := fs.String("email", "", "登录邮箱")
	_ = fs.Parse(args)
	if *email == "" {
		return fmt.Errorf("需要 --email")
	}
	c, err := claude.New("")
	if err != nil {
		return err
	}
	if _, err := c.LoginMethods(*email); err != nil {
		return err
	}
	if err := c.SendMagicLink(*email, "/onboarding?"); err != nil {
		return err
	}
	fmt.Println("验证码已发送，请查收邮箱后执行 verify")
	return nil
}

func cmdVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	email := fs.String("email", "", "登录邮箱")
	code := fs.String("code", "", "6 位验证码")
	_ = fs.Parse(args)
	if *email == "" || *code == "" {
		return fmt.Errorf("需要 --email 和 --code")
	}
	c, err := claude.New("")
	if err != nil {
		return err
	}
	resp, err := c.VerifyMagicLink(*email, *code)
	if err != nil {
		return err
	}
	out := map[string]any{
		"success":      resp.Success,
		"email":        c.Email,
		"account_uuid": c.AccountUUID,
		"org_uuid":     c.OrgUUID,
		"session_key":  c.SessionKey,
	}
	return printJSON(out)
}

func cmdBootstrap(args []string) error {
	fs := flag.NewFlagSet("bootstrap", flag.ExitOnError)
	sk := fs.String("session-key", envOr("CLAUDE_SESSION_KEY", ""), "claude.ai sessionKey")
	_ = fs.Parse(args)
	if *sk == "" {
		return fmt.Errorf("需要 --session-key 或环境变量 CLAUDE_SESSION_KEY")
	}
	c, err := claude.New(*sk)
	if err != nil {
		return err
	}
	if err := c.RefreshAccount(); err != nil {
		return err
	}
	return printJSON(map[string]any{
		"email":        c.Email,
		"account_uuid": c.AccountUUID,
		"org_uuid":     c.OrgUUID,
		"session_key":  c.SessionKey,
	})
}

func cmdCheckout(args []string) error {
	fs := flag.NewFlagSet("checkout", flag.ExitOnError)
	sk := fs.String("session-key", envOr("CLAUDE_SESSION_KEY", ""), "claude.ai sessionKey")
	iban := fs.String("iban", "", "可空，默认自动生成")
	name := fs.String("name", "", "可空，默认随机")
	email := fs.String("email", "", "账单邮箱（默认用账号邮箱）")
	country := fs.String("country", "", "国家代码，空=随机 SEPA 国家")
	line1 := fs.String("line1", "", "可空，默认随机")
	line2 := fs.String("line2", "", "可空，默认随机")
	city := fs.String("city", "", "可空，默认随机")
	state := fs.String("state", "", "州/省")
	postal := fs.String("postal", "", "可空，默认随机")
	plan := fs.String("plan", "max_20x", "套餐")
	interval := fs.String("billing-interval", "monthly", "计费周期")
	pollSec := fs.Int("poll-sec", 3, "轮询间隔秒")
	timeoutSec := fs.Int("timeout-sec", 120, "轮询超时秒")
	exportPath := fs.String("export-sub2json", "", "成功后顺便导出 sub2json 路径")
	sub2URL := fs.String("sub2-url", envOr("SUB2API_URL", ""), "导出时可选 cookie-auth")
	sub2Key := fs.String("sub2-key", envOr("SUB2API_KEY", ""), "导出时可选 cookie-auth")
	_ = fs.Parse(args)

	if *sk == "" {
		return fmt.Errorf("需要 --session-key")
	}

	profile, err := billingrand.Random(*country)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*name) != "" {
		profile.Name = *name
	}
	if strings.TrimSpace(*line1) != "" {
		profile.Line1 = *line1
	}
	if strings.TrimSpace(*line2) != "" {
		profile.Line2 = *line2
	}
	if strings.TrimSpace(*city) != "" {
		profile.City = *city
	}
	if strings.TrimSpace(*state) != "" {
		profile.State = *state
	}
	if strings.TrimSpace(*postal) != "" {
		profile.PostalCode = *postal
	}
	if strings.TrimSpace(*iban) != "" {
		profile.IBAN = *iban
	}
	if strings.TrimSpace(*country) != "" {
		profile.Country = strings.ToUpper(*country)
	}

	c, err := claude.New(*sk)
	if err != nil {
		return err
	}
	if err := c.EnsureOrg(); err != nil {
		return err
	}

	opt := claude.CheckoutOptions{
		Plan:            *plan,
		BillingInterval: *interval,
		IPCountryHint:   profile.Country,
		IBAN:            profile.IBAN,
		Address:         profile.ToBilling(firstNonEmpty(*email, c.Email)),
		PollInterval:    time.Duration(*pollSec) * time.Second,
		PollTimeout:     time.Duration(*timeoutSec) * time.Second,
	}

	fmt.Fprintf(os.Stderr, "全自动结账: plan=%s country=%s name=%s iban=%s\n", opt.Plan, profile.Country, profile.Name, profile.IBAN)
	result, err := c.RunSEPACheckout(opt)
	if result != nil {
		_ = printJSON(map[string]any{"checkout": result, "billing": profile})
	}
	if err != nil {
		return err
	}
	_ = c.FinishOnboarding(profile.DisplayName, profile.Name)
	if err := c.AcceptPrivacy(); err != nil {
		return fmt.Errorf("结账成功但同意 privacy 失败: %w", err)
	}
	fmt.Fprintf(os.Stderr, "privacy 已同意（grove_enabled）\n")
	if sub, e := c.GetSubscriptionDetails(); e == nil {
		_ = printJSON(map[string]any{"subscription_details": sub})
	}

	if *exportPath != "" {
		if err := exportSub2(c, *exportPath, *sub2URL, *sub2Key); err != nil {
			return fmt.Errorf("结账成功但导出 sub2json 失败: %w", err)
		}
		fmt.Fprintf(os.Stderr, "已导出 sub2json: %s\n", *exportPath)
	}
	return nil
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	sk := fs.String("session-key", envOr("CLAUDE_SESSION_KEY", ""), "sessionKey")
	sid := fs.String("session-id", "", "Stripe/Claude checkout session id (cs_live_...)")
	_ = fs.Parse(args)
	if *sk == "" || *sid == "" {
		return fmt.Errorf("需要 --session-key 和 --session-id")
	}
	c, err := claude.New(*sk)
	if err != nil {
		return err
	}
	if err := c.EnsureOrg(); err != nil {
		return err
	}
	st, err := c.GetCheckoutStatus(*sid)
	if err != nil {
		return err
	}
	return printJSON(st)
}

func cmdExportSub2JSON(args []string) error {
	fs := flag.NewFlagSet("export-sub2json", flag.ExitOnError)
	sk := fs.String("session-key", envOr("CLAUDE_SESSION_KEY", ""), "sessionKey")
	outPath := fs.String("o", "sub2-account.json", "输出路径，- 表示 stdout")
	sub2URL := fs.String("sub2-url", envOr("SUB2API_URL", ""), "可选，调用 cookie-auth 丰富 credentials")
	sub2Key := fs.String("sub2-key", envOr("SUB2API_KEY", ""), "可选 sub2api 秘钥")
	notes := fs.String("notes", "", "notes 字段")
	_ = fs.Parse(args)
	if *sk == "" {
		return fmt.Errorf("需要 --session-key")
	}
	c, err := claude.New(*sk)
	if err != nil {
		return err
	}
	// bootstrap 失败时仍允许导出最小 session_key 形态
	_ = c.RefreshAccount()
	return exportSub2(c, *outPath, *sub2URL, *sub2Key, *notes)
}

func cmdUploadSub2API(args []string) error {
	fs := flag.NewFlagSet("upload-sub2api", flag.ExitOnError)
	sk := fs.String("session-key", envOr("CLAUDE_SESSION_KEY", ""), "sessionKey")
	sub2URL := fs.String("sub2-url", envOr("SUB2API_URL", ""), "sub2api 地址")
	sub2Key := fs.String("sub2-key", envOr("SUB2API_KEY", ""), "sub2api 秘钥")
	outPath := fs.String("o", "", "可选：同时把上传 payload 存为 sub2json")
	notes := fs.String("notes", "Imported from claude-sepa Go protocol", "notes")
	_ = fs.Parse(args)
	if *sk == "" || *sub2URL == "" || *sub2Key == "" {
		return fmt.Errorf("需要 --session-key --sub2-url --sub2-key")
	}

	c, err := claude.New(*sk)
	if err != nil {
		return err
	}
	_ = c.RefreshAccount()

	api := sub2.NewAPI(*sub2URL, *sub2Key)
	payload, _, err := sub2.ExportWithOptionalAuth(sub2.ExportInput{
		SessionKey:  c.SessionKey,
		Email:       c.Email,
		OrgUUID:     c.OrgUUID,
		AccountUUID: c.AccountUUID,
		Notes:       *notes,
	}, api)
	if err != nil {
		return err
	}
	if *outPath != "" {
		if err := sub2.WriteJSON(*outPath, payload); err != nil {
			return err
		}
	}
	created, err := api.CreateAccount(payload)
	if err != nil {
		return err
	}
	return printJSON(map[string]any{
		"uploaded": true,
		"account":  created,
		"payload":  payload,
	})
}

func exportSub2(c *claude.Client, outPath, sub2URL, sub2Key string, notes ...string) error {
	n := ""
	if len(notes) > 0 {
		n = notes[0]
	}
	var api *sub2.APIClient
	if sub2URL != "" && sub2Key != "" {
		api = sub2.NewAPI(sub2URL, sub2Key)
	}
	payload, _, err := sub2.ExportWithOptionalAuth(sub2.ExportInput{
		SessionKey:  c.SessionKey,
		Email:       c.Email,
		OrgUUID:     c.OrgUUID,
		AccountUUID: c.AccountUUID,
		Notes:       n,
	}, api)
	if err != nil {
		return err
	}
	return sub2.WriteJSON(outPath, payload)
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
