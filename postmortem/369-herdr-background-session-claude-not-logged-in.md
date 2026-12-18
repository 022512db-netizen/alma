# Postmortem: Alma 上创建的 Claude Code 报「Not logged in」，同一台电脑的 Terminal 手动打开正常

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-369 |
| **严重级别** | P0（Alma 上新建的 Claude Code 全部不可用，同时影响所有依赖 macOS Keychain 的 CLI 工具） |
| **影响范围** | macOS 上使用 Herdr Core 的 Alma 桌面版（尤其是配置了远程 SSH 互联或开机前由 SSH/后台拉起 `herdr-core` 的机器） |
| **发现时间** | 2026-12-18（HQ 重启后，Alma 新建的 Claude Code 全部报 `Not logged in · Please run /login`，同一台 Mac 的 Terminal 手动开 `claude` 正常对话） |

## 现象

2026-12-18 在 HQ 上观察到：
- 通过 Alma 新建的三个 Claude Code 会话（18:03–18:05）第一句全部返回 `authentication_failed`：`Not logged in · Please run /login`。
- 中间 18:04 在同一台 Mac 的系统 Terminal 手动运行 `claude`，对话完全正常。
- 在 Alma/Herdr 终端内排查：`claude auth status` 返回 `"loggedIn": false`、`security show-keychain-info` 与 `security find-generic-password -s "Claude Code-credentials" -w` 均退出码 36（`User interaction is not allowed.`），`launchctl managername` 返回 `Background`（而非 `Aqua`），`herdr-core` 的 `hello` RPC 返回 `login_session: { gui: false, id: 100048, user: 501 }`。

## 根因

1. **SSH 先于桌面 App 拉起 `herdr-core`，使其落入 `Background` 会话。**
   开机后（17:24:23），远程配对的 Mac 通过 SSH（`sshd-session: yetone@notty`）在 17:25:10 运行 `herdr-core connect`，此时 Alma 尚未启动（17:26:30）。`herdr-core serve` 与 `herdr-core hold` 随之直接在 SSH 的非 GUI `Background` launchd 会话（`login_session.gui = false`）中启动。
2. **macOS Keychain 拒绝非 GUI 会话读取密码项。**
   Claude Code 在 macOS 上将 OAuth 凭据存放在登录钥匙串（`Claude Code-credentials`），并经 `security find-generic-password -w` 读取。在 `Background` 会话中 Security.framework 拒绝访问钥匙串并返回 `errSecInteractionNotAllowed`（退出码 36），因此所有在该 holder 下创建的终端都会认为未登录（同根因也会令 `gh`、`git-credential-osxkeychain` 等失败）。
3. **Alma 现有的 `RepairLostSession` 只检查了「注销后失效的 bootstrap port」，漏掉了 `Background` 会话。**
   `herdr-core` 自身刻意保留健康的 SSH core（"Viewing a healthy SSH core does not replace it"），而 Alma 启动时调用的 `RepairLostSession()` 只检查了 `hc exec "/usr/bin/id -un"` 是否退化成纯数字 UID。在 `Background` 会话里 `id -un` 仍然正常返回用户名，因此 `RepairLostSession()` 误判 core 健康，没有触发 `herdr-core server restart` 将其迁入 Alma 所在的 `Aqua` GUI 会话并淘汰旧的 `Background` holder。

## 修复

1. **扩展 `RepairLostSession()`（Go `coresetup.go` + Node `core-setup.ts`）**：
   - 在 `id -un` 正常的前提下，继续对比 Alma 自身与 `herdr-core` 内部的 `/bin/launchctl managername`。
   - 仅当 Alma 自身运行在 `Aqua` GUI 会话且 `herdr-core` 运行在非 `Aqua` 会话（如 `Background`、`StandardIO`）时，自动执行 `herdr-core server restart` 将 core 迁入 `gui/<uid>`（`Aqua`），并让 `herdr-core` 自动淘汰旧会话 holder（既有终端保活，新建终端进入新的 `Aqua` holder）。
   - 无头/SSH 运行的 Alma 自身不是 `Aqua`，不会误触发重启。
   - 增加单飞保护（`repairing`）与 `WaitPending()`，避免并发探测重复重启。
2. **覆盖运行期重连与新建终端竞态（Go `runtime.go` / `corecall.go` / `hublisten.go` / `g136_herdrgo.go` + Node `index.ts` / `core-source.ts`）**：
   - 修复成功后立即 `Hub.Kick()`，让连接迅速切到新 core。
   - 监听 `HerdrHub` 从离线恢复到在线的边沿，运行期间若 core 被停掉后又被 SSH 拉起，同样自动迁回 `Aqua`。
   - 在 `openShell` 创建新的本地终端前（仅 macOS），等待在途的 `WaitPending()`，并用一次轻量的 `hello` RPC（约 0.3 ms）检查 `login_session.gui === false`；若命中则在真正 `terminal.run` 之前同步完成修复（失败/无头带 60 s 冷却），彻底消除启动期竞态以及短于 15 s 宽限期的 SSH 替换窗口。

## 验证

- 在隔离的 `HC_SESSION` 沙箱中用本机真实 `hc 0.1.23` 复现：带 `SSH_CONNECTION` 启动后 `hello.login_session.gui === false`、`launchctl managername === Background`、`claude auth status` 返回 `loggedIn: false`；按 `startCoreVerb` 相同方式（`setsid` + `zsh -ilc "exec ... server restart"`）从非 SSH 环境重启后，旧 holder 自动降为 `current: false`（原有终端保持存活），新 core 切入 `Aqua`（`login_session.gui === true`），新建终端拉起新 `Aqua` holder，`claude auth status` 立即变为 `loggedIn: true`。
- 新增 Go 与 Vitest 单元测试覆盖 `Background` 检测、健康 `Aqua` 跳过、无头 `Background` Alma 跳过、探针失败跳过、单飞与 `WaitPending()`、以及 `openShell` 前置检查与冷却。

## 教训

- macOS 上「能查到用户名（`id -un` 正常）」不等于「处于 GUI 会话（`Aqua`）且能访问登录钥匙串」。
- 多机 SSH 互联的场景下，重启后外部 SSH 往往比本地桌面 App 更早唤醒本地守护进程；凡是会派生用户交互终端的后台服务，桌面端接管时都必须校验并对齐 launchd 会话类型，不能只在启动时做一次性粗粒度探测。

## 复发与补充修复（同日，0.4.2804 之后）

Core 迁入 Aqua 后，`server.restart` 会保留旧进程。HQ 的 `server.status` 同时显示了两个 holder。旧 holder 标记为 `current: false`，仍然托管 434 个终端，其中 412 个运行着休眠脚本。此时 `hello`、`machine.exec` 和新标签页的登录检测都成功，旧标签页唤醒 Claude 时仍然读不到钥匙串。

Go 和 Node 在 `agent.start` 复用本机终端时也检查桌面会话。仅当 Core 已进入图形会话、前台是启用 keep 的根 Shell、其父进程是 SSH 启动且已退役的 holder 时，才在该标签页的命令提示符处请求重建。Shell 自行检查 PID、Background 状态和后台任务，再让 Herdr 的 keep 机制在当前 holder 上恢复同一地址。确认新进程的父进程、前台类型和提示符之后，才发送原来的启动命令。重建会清除临时 Shell 状态，不能批量重启有任务的用户终端。

复现时要让 SSH 先启动隔离的 HC_SESSION 并创建 kept 终端，再从桌面执行 server restart。对原地址唤醒并启动代理，检查新 Shell 的父进程属于当前 holder，在该终端内核对 launchctl managername 和 claude auth status。仅验证新标签页会漏掉这个回归。
