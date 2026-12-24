# Postmortem: 线程消息被陈旧快照吞噬（消息消失 bug 家族）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-011 |
| **严重级别** | P0 - 最严重（用户消息/回复凭空消失，必须刷新才恢复） |
| **影响范围** | 新聊天首轮流式回复；同线程后续每一轮提交 |
| **发生时间** | 潜伏 2025-12-19 起；2026-07-17 起每日必现 |
| **修复 Commits** | `9ac64005`（个案）、`3b635908`（根治：threadStateLedger） |

## 事故描述

两个表现，同一根源：

1. **首轮消失**：main page 发消息 → thinking 指示器走完 → assistant 回复整条消失，Cmd+R 刷新后才出现（DB 里始终是完整的，纯渲染层丢失）。
2. **二轮灭史**：在同一线程提交第二条 user message，第一轮的 user + assistant 全部被删，只剩新提交的消息。

历史上 PM-120、new-chat blink 等多起事故均属同族。

## 根因分析

### 结构病根：线程消息有六个互相竞争的事实来源

组件 state（WS 实时合并）、SWR `thread-<id>` cache、deltaAccumulator、activePathRef、乐观消息、服务端 DB —— 它们之间的每个"同步点"都在做**无凭证的整体覆盖**，谁最后写谁赢。

### 引爆链（git 考古，三个 commit 分三次埋雷）

| 时间 | Commit | 埋的雷 |
|------|--------|--------|
| 2025-12-19 | `bf2cda90` | 引入 "swrThread → setCurrentThread 整体替换" 的同步 effect（大图线程加载优化的副产品）——**覆盖模式诞生** |
| 2026-05-05 | `c1ef3b1c` | 新聊天握手给 cache 预热只含乐观 user 消息的快照；此后流式消息只进组件 state、**从不回写当前线程 cache** ——**冻结快照诞生** |
| 2026-07-17 | `0333eb8c` | ThreadGenerationCacheSync 在每次生成开始/结束给 cache 打 isGenerating 补丁 → swrThread 对象换身份 → **每一轮生成都扣动扳机**：同步 effect 拿冻结快照覆盖 live state |

覆盖后 activePath 同时被覆盖，后续所有 message_updated/delta 被守卫拒绝——**不可自愈**。二轮灭史还叠加：复活的 optimistic-user1 被新 user2 的"替换 optimistic"逻辑吞掉。

### 为什么反复出现且越修越多

每个 commit 局部看都合理（修 bug/做优化），但没有统一的状态模型约束——每修一个症状就新增一个"同步点"，同步点本身成为下一个覆盖源。个案修复（如 `9ac64005` 依赖 deltaAccumulator 保护）会被别的机制（generation_completed 清空 accumulator）击穿。**加上 CI 从未跑过单测**，回归畅通无阻进 main。

## 修复方案

### 核心：`src/lib/threadStateLedger.ts`（`3b635908`）—— 唯一合并规则

> **不变量：快照要删除一条消息必须出示凭证** —— 该 id 有 tombstone（明确删除/回滚），或快照来自一次**发起时间晚于该消息最后活写入**的真实服务端 fetch（权威排除，如版本切换）。其余一律只增不删。**cache 来源对象（预热/flag 补丁/切走回写）只准合并元数据，禁止触碰消息数组。**

- `fetchThread` 给真实 fetch 结果盖 `__fetchRequestedAt` 章，区分真 fetch 与 cache 补丁；
- 每个 WS 写入 `markLiveWrite`；删除/回滚 `addTombstone`；版本切换的合法丢弃记 `pathDropped`；
- **VanishGuard**（自愈兜底）：任何 state 迁移无凭证丢掉近期活跃消息 → 下一次 commit 自动恢复 + `console.error` + PostHog 事件 `thread_messages_vanish_guard_triggered`。

## 预防措施

1. **规则强制**：任何快照应用（SWR effect、thread_updated refetch、未来新增）必须走 `reconcileSnapshot`/`applyCacheMetadata`，禁止直接 `setCurrentThread(快照)` —— 见 CLAUDE.md "Thread Message State" 节。
2. **回归测试**：`src/lib/threadStateLedger.test.ts` 覆盖全部历史事故形态；`.github/workflows/tests.yml` 每个 push/PR 跑全量 vitest（本事故前 CI 从不跑测试）。
3. **真机回归 harness**：`scripts/e2e-chat-stream-regression.mjs`（CDP :9222，三连轮验证消息全存活）。
4. **遥测告警**：VanishGuard 触发即 PostHog 上报——任何一次触发都等于新 P0，按事件溯源肇事迁移。

## 经验教训

- 多来源状态 + ad-hoc 同步 = 定时炸弹；同步点越多，爆炸概率越高。修这类 bug 不能再加同步点，必须收口成单一规则。
- "快照覆盖 live 状态"的写法一律有罪，除非能证明快照更新。
- 自愈兜底（guard + 遥测）比"相信这次修对了"可靠：未来回归时用户无感、开发者有告警。
- 没有 CI 跑测试的仓库，回归测试等于不存在。
