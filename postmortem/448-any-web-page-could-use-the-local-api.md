# 448: 任何网页都能调用本地 API

日期：2026-12-24 · 平台：桌面端、alma-server · 严重级别：P0

## 现象

Alma 开着的时候，浏览器里打开的任何网页都能向 `http://127.0.0.1:23001` 发请求。`POST /api/terminal/exec` 会直接执行命令，所以打开一个恶意网页就等于让它在这台电脑上运行程序。没有收到过被利用的报告，是开源前的安全检查发现的。

## 根因

服务只监听 `127.0.0.1`，当初把这当成了边界：“能连上的都是本机程序”。但浏览器也在本机，它替每个网页发请求。具体有三个口子：

1. **`Access-Control-Allow-Origin: *`**：Node 的 `cors()` 和 Go 的 `httpx.Common` 给每个回答都加上了它，网页不但能发请求，还能读到回答。
2. **WebSocket 不受 CORS 管**：`/ws/threads` 等接受任何来源的握手。
3. **DNS 重绑定**：网页把自己的域名解析到 `127.0.0.1`，在浏览器眼里就是同源。

只删掉 `*` 不够：不需要预检的 POST 照样会发出来并执行，网页只是读不到回答。

## 修复

请求进门先检查，Go 在 `internal/originguard`，Node 在 `electron/origin-guard.ts`，不通过返回 403：

- 有 `Origin`：必须是这个请求自己去的地址。别的本机端口也不行，因为预览的网页就在那里。
- `Host`：必须是 IP、`localhost` 或公网 DNS 不会给出的名字。
- 没有 `Origin` 但 `Sec-Fetch-Site` 说来自别的网站：只允许打开链接（登录回调要用）和显示图片、音视频。
- 浏览器扩展只能用 `/api/browser-relay/config` 和 `/ws/browser-relay`。
- `ALMA_ALLOWED_ORIGINS` 放行反向代理或自己的网页。

App、`alma` 命令、curl、Node 和 Bun 都不发这些头，不受影响。手机经中继来的请求已经过配对验证，隧道转发时去掉网页的 `Origin`。

Go 和 Node 读同一份用例表 `server-go/internal/originguard/testdata/cases.json`，规则改了一边，另一边的测试会失败。

## 教训

- “只监听 127.0.0.1”挡得住别的电脑，挡不住本机浏览器里的网页。没有密码的本地服务必须检查 `Origin` 和 `Host`。
- CORS 决定的是网页能不能**读**回答，不决定请求会不会**执行**。
- 新开的本地 HTTP 或 WebSocket 端口，要么走这个检查，要么自带令牌。
