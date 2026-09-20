# Postmortem: 手机端「渲染不出 message card」——两台桌面端争抢同一中继配对

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-265 |
| **严重级别** | P0 - 严重（手机端所有会话打不开，且表现为"列表在、消息没了"） |
| **影响范围** | 通过 relay.alma.now 连接的 iOS 原生端；只要有第二台桌面端（哪怕是隐藏的测试实例）拿着同一份配对码上线就会触发 |
| **发生时间** | 2026-09-20 23:20 (+0800) 用户报告；03:16 复现并定位 |
| **持续时间** | 断续约 4 小时（两台桌面端并存的整个时段） |
| **修复 Commits** | 1 个 |

## 事故描述

用户在手机上打开任一会话，列表正常但消息区一片空白（无 user card、无 assistant card）。iOS 端本身没有任何 bug：Debug/Release、mock 后端、直连真实后端、E2E 中继四条路径都能正常渲染。

真正的机制在中继层：

1. 中继（Node 版与 Cloudflare 版）对同一 `tokenHash` 只保留一个桌面 agent，新的注册会把旧的以 `4000: Replaced by a newer connection` 关掉。
2. 桌面端 `MobileRelayClient` 把 4000 当作普通掉线，1 秒后就重连，又把对方顶掉。两台桌面端由此每秒互相替换。
3. 手机每次请求都落到"此刻在线"的那台。线程列表来自 A 机，点进去的 `GET /api/threads/:id` 却打到 B 机——不同的 SQLite 库——404，于是列表在、消息不在；再刷新可能整页 skeleton。

第二台桌面端来自本会话为验证 UI 而启动的隐藏 dev 实例：其 profile 复制了用户设置，因此带着同一份中继配对码和账号 token 上线。

## 时间线

| 时间 | 事件 |
|------|------|
| 23:19–23:21 | 用户从手机发出「打招呼」「用户简单问候」，随后报告 message card 渲染不出 |
| 23:30 | 隐藏测试实例（23004）以复制的 profile 启动，开始与用户桌面端（23002）互相顶替 |
| 03:16 | Release 模拟器线程列表卡在 skeleton；`/api/mobile-relay/status` 显示 23004 `lastError: Relay connection closed (4000: Replaced by a newer connection)`，23002 的 `connectedAt` 每几秒变一次 |
| 03:18 | `kill -9` 测试实例后用户桌面端连接稳定，模拟器列表与会话（用户气泡 + 回复）立即正常 |
| 03:25 | 桌面端修复：被顶替即停手 + 「改用这台」手动接管；单测 4 例通过；设置页实机截图验收 |

## 根本原因

`electron/mobile-relay-client.ts` 的 `close` 处理没有区分"被同配对的另一台顶替"（4000）与"网络掉线"，两者都走指数退避重连，起始 1 秒。两台同配对的桌面端因此形成无限互顶，而中继协议上本就是"后注册者赢"，没有任何一方会退出。

## 修复

- `MobileRelayClient` 新增状态 `replaced`：收到 4000 后停止自动重连，`lastError` 固定为 "Another Alma desktop took over this pairing"，并打日志。
- 新增 `reconnect()`：清掉退避计时器后主动重拨，用于人为接管；`POST /api/mobile-relay/reconnect` 暴露给 UI。
- 设置页 Remote Access：琥珀色状态点「Taken over / 已被接管」+ 一句说明 + 「Use this Mac / 改用这台」按钮；EN/ZH/JA 三语。
- `electron/mobile-relay-client.test.ts`：被顶替不重连、`reconnect()` 主动接管、普通掉线仍自动重连、被顶替后 stop 报 stopped。

## 经验教训

1. **协议里"后来者赢"的语义必须在客户端同样落地**：服务器只顶掉旧连接却不告诉它"别回来"，等价于没有仲裁。
2. **隐藏测试实例绝不能携带用户的中继 token/配对码**：复制 profile 前先禁用 mobile relay，否则测试实例会劫持手机会话，把"手机看到的东西"整个污染。
3. **"列表在、消息没了"要先怀疑数据源不一致而不是渲染层**：两条 GET 命中不同后端的症状与前端 bug 几乎一样，先查 `connectedAt` 是否抖动。
4. 杀实例按 pid（`pkill -9 -P <pid>; kill -9 <pid>`），文本模式匹配会误杀自己的 shell。
