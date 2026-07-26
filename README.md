# Claude 20x Auto (SEPA)

本地 Web UI：微软账号池 → Claude magic-link 登录 → 德国 SEPA Max 结账 → privacy → sub2api OAuth 导出/推送。

仓库：<https://github.com/CScorpion-h/claude-20x-auto>

## 界面预览

![Claude SEPA Auto UI](docs/images/ui.png)

左侧配置代理 / 账号 / sub2api，右侧实时任务日志。

## 功能

- **粘性 SOCKS5 代理**：模板里用 `{sid}`，一号一会话
- **IMAP magic-link**：读邮件 nonce，完成 Claude 登录
- **全自动 SEPA**：账单/IBAN 固定 DE；成功后 IBAN 可复用
- **账号池**：文本框粘什么就跑什么（不会误跑池里旧号）；`done` 不会被自动打回
- **sub2api**：OAuth 批次 JSON 导出，可选自动推送

## 快速开始（源码）

要求：Go 1.22+（本仓库 `go.mod` 以实际版本为准）、Windows 可直接跑 UI。

```bash
go build -o claude-sepa-ui.exe ./cmd/claude-sepa-ui
./claude-sepa-ui.exe -addr 127.0.0.1:8787 -data data -open
```

浏览器打开 <http://127.0.0.1:8787/>。

### 使用步骤

1. 填写 SOCKS5 代理模板并「保存代理」
2. 账号框粘贴（每行一条）：
   `email----password----clientId----refreshToken`
3. 设置并发 / 等码秒数，点「全自动跑」
4. （可选）配置 sub2api，勾选自动导出/推送

账号示例见 [`deploy/accounts.example.txt`](deploy/accounts.example.txt)。

## 一键部署包

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/pack-deploy.ps1
```

产物：`release/claude-sepa-ui-deploy.zip`（脱敏空 `data/`）。解压后双击 `start.bat`。说明见包内 `README.txt`。

## 数据目录

运行时写入 `data/`（已 gitignore，勿提交）：

| 文件 | 说明 |
|------|------|
| `ms_accounts.json` | 微软账号池 |
| `proxy_template.json` / `proxy_pool.json` | 代理 |
| `jobs.json` | 任务与日志（含 sessionKey） |
| `iban_pool.json` | 成功结账 IBAN 复用库 |
| `sub2api.json` | sub2api 配置 |
| `exports/` | OAuth / sk 导出 |

## 账号池说明（当前行为）

- **文本框** = 本次要跑的账号；全自动只会跑框内解析出的邮箱
- **持久化池** = 凭证与状态（`idle` / `running` / `done` / `failed`）
- 重复导入同邮箱：更新凭证并置为可跑
- `done` 保持 `done`，不会整池自动重置；要重跑请再粘贴导入
- 进程强杀可能导致个别账号卡在 `running`：把该行再贴进文本框导入即可恢复

## 开发

```text
cmd/claude-sepa-ui   Web UI 入口
cmd/claude-sepa      CLI（如有）
internal/webui       HTTP + 嵌入式页面
internal/claude      登录 / 结账 / Stripe
internal/msmail      微软账号池 + IMAP
internal/ibanpool    IBAN 复用
internal/sub2        导出与推送
deploy/              一键包静态说明与启动脚本
scripts/pack-deploy.ps1
```

## License

仅供学习与自用自动化研究，请遵守 Claude / Microsoft / 当地支付相关条款。
