Claude SEPA UI — 一键部署包（已脱敏）
====================================

启动
----
双击 start.bat 即可。浏览器会打开 http://127.0.0.1:8787/

首次使用
--------
1. 在「代理模板」填入你的 SOCKS5 模板（占位符 {sid} 会自动替换，用于粘性 IP）
   示例：socks5://USER-region-Rand-sid-{sid}-t-120:PASSWORD@host:3000
2. 点「保存代理」，需要时可「检测代理」
3. 在账号框粘贴微软账号（格式见 data/accounts.example.txt），点「全自动跑」
   注意：只会跑文本框里的账号，不会误跑池里旧号
4. 按需配置 sub2api（URL / 账密或 API Key），可选自动导出/推送

数据目录 data/
--------------
ms_accounts.json     微软账号池
proxy_template.json  代理模板
proxy_pool.json      生成的代理条目
jobs.json            任务与日志（含 sessionKey，请勿外传）
iban_pool.json       成功结账后复用的 IBAN 库
sub2api.json         sub2api 配置（勿泄露）
exports/             OAuth / sessionKey 导出文件

本包不含任何真实账号、代理密码、sessionKey 或导出 token。
请勿把填入真实数据后的 data/ 目录再二次分发。

命令行（可选）
--------------
claude-sepa-ui.exe -addr 127.0.0.1:8787 -data data -open=false
