# Postmortem: 消息消失（线程状态破坏）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-155 |
| **严重级别** | P0 - 严重（数据完整性：用户消息/助手回复凭空消失） |
| **影响范围** | 所有使用主窗口发送消息的用户；任何新聊天线程的首轮回复，以及同一线程的后续轮次 |
| **发生时间** | 2025-12-19（初次埋雷）~ 2026-07-20（第二次 P0 收口） |
| **持续时间** | 潜伏约 8 个月；2026-07-17 集中修复，2026-07-20 发现 thread-entry / retry 状态缺口 |
| **修复 Commits** | 4 个 |

## 事故描述

用户在聊天线程中输入消息后，出现两类典型症状：

1. **首轮消失**：在主页面发送新聊天 → thinking 指示器跑完 → 完整的助手回复在 UI 上消失，直到手动刷新（Cmd+R）后才重新出现。数据库检查发现消息始终完整，问题仅出在渲染层。
2. **二轮灭史**：在同一线程发送第二条用户消息后，第一轮的用户消息和助手回复从界面上被彻底删除，只剩新发送的消息。此前历史上的 PM-120、new-chat 闪烁等问题均属同一根源。

该问题的根源在于多个状态来源（组件 state、SWR 缓存、deltaAccumulator、activePathRef、乐观插入、服务端 DB）之间缺乏统一的合并规则，任意一次 ad-hoc 同步都可能用一份陈旧的快照完全覆盖当前活跃的消息列表，从而造成渲染层数据丢失。随着 2026-07-17 的生成缓存同步逻辑（`ba6de015`）被部署，该问题由偶发变为每日必现。

## 时间线

| 时间 | 事件 | 关联 Commit |
|------|------|--------|
| 2025-12-19 | 引入 “swrThread → setCurrentThread 整体替换”的同步 effect（大图线程加载优化），覆盖模式诞生 | `6848ab66` |
| 2026-05-05 | 新聊天握手预热只含乐观用户消息的快照；此后流式消息只进组件 state，从不回写线程 cache，造成冻结快照 | `3a7b5620` |
| 2026-07-17 上午 | 部署 ThreadGenerationCacheSync 的 isGenerating 标志补丁，每次生成结束均触发 swrThread 对象身份变更，导致每一轮都扣动扳机 | `ba6de015` |
| 2026-07-17 20:28 | 针对首轮消息消失的紧急个案修复 | `7bf5f5b5` |
| 2026-07-17 20:46 | 引入线程状态账本（Thread State Ledger）作为唯一合并规则，从根本上终结消失消息 bug 家族 | `6b0a1b90` |
| 2026-07-17 22:48 | 添加永久防护：CI 强制运行测试、VanishGuard 遥测、开发规范文档，杜绝同类回归 | `47ffb231` |
| 2026-07-20 | 生产环境再次偶发：切换 thread 后只剩首条 User，继续提交时新 User 替换旧 User；确认旧修复没有覆盖 `prev=null` 的 route-entry cache，也没有覆盖服务端 Retry 的持久化中间态 | `v0.0.882` |

## 2026-07-20 复发：为什么“根治”后仍然出现

上一次修复保护的是**同一已挂载 thread 的 live state 迁移**。本次复发来自两个不在该模型内的状态缺口：

1. **Route entry 绕过账本**：切换 thread 时 `currentThread` 会先变成 `null`。旧 SWR cache 随后进入 `applyCacheMetadata(prev=null, cached)`，该函数只能整包采用缓存；因此只含首条 User 的历史 cache 仍可短暂变成可提交状态。VanishGuard 也无法比较前后消息，因为这是一次 `null -> thread` 初始化，不是同 thread 的消息删除。
2. **Retry 提前持久化截断**：服务端在 Retry 开始时调用 `beginReplaceAtSlot()`，立即把 `activePath` 截成目标消息之前的前缀，却要等首个流式片段才插入替换 Assistant；图像模型甚至可能等待 60–180 秒。此时切换回来，数据库本身就只返回前缀。原注释中的 “new message will be added shortly” 是错误时序假设。
3. **Role-only optimistic 匹配扩大损害**：`mergeMessageIntoThread` 在找不到相同 depth 的 optimistic 消息时，会回退到“同 role 的最后一个 optimistic”。旧 cache 中复活的 `optimistic user1` 因而可能被真实 `user2` 替换，形成用户看到的“新 User 把旧 User 吞掉”。

### 第二次修复的不变量

- 每次 route entry 建立新鲜度 fence；普通历史必须等待一次在 fence 之后发起的 fetch，旧 cache 只能同步元数据。唯一例外是带 `fromNewChatPreview` 的显式新聊天握手。
- 删除 role-only optimistic 回退；真实消息只能替换相同 depth 的 optimistic 占位。
- `activePath` 截断、替换消息插入、activePath append 合并到同一个 SQLite transaction；Retry 运行期间不再暴露持久化的半状态。
- 对已停止生成的旧 thread 做 extension-only 路径审计：只有消息树证明现有 activePath 是完整路径的严格前缀时才接回后缀，不改变既有分支选择。
- 新增回归测试覆盖 entry fence 和跨 depth optimistic 误替换。

## 根因分析

### 根本问题：多个竞争的事实来源与无凭证的整体覆盖

系统中的线程消息有六个同时存在的“事实来源”：

- 组件 state（通过 WebSocket 实时合并）
- SWR 缓存 `thread-<id>`
- deltaAccumulator（增量流式暂存）
- activePathRef（可见消息路径）
- 乐观插入（optimistic 消息占位）
- 服务端数据库

每次在它们之间同步时，代码都使用**无凭证的整体覆盖**——“最后写者胜”，任何一个来源的陈旧快照都可能成为胜利者，用不完整的数据替换掉实时状态。

### 问题 1：swrThread 同步 effect 使用整体替换，丢弃流式消息

**文件**: `src/components/ChatLayout.tsx`

**问题**：`useEffect` 中监听 `swrThread` 的变化，当 SWR 对象身份改变时（无论是真实 fetch 还是缓存补丁），直接执行 `setCurrentThread(nextThread)` 和 `setActivePath(...)`，将组件状态整体替换为可能缺少流式消息的缓存快照。

```typescript
// 原问题代码（简化自 7bf5f5b5 修复前的逻辑）
useEffect(() => {
    if (!swrThread) return;
    // 直接整体替换 —— 若 swrThread 是陈旧缓存，流式消息会丢失
    setActivePath(swrThread.messages.map(m => m.id));
    const nextThread = applyPendingDeletions(swrThread);
    rebuildMessageIndex(nextThread?.messages ?? []);
    setCurrentThread(nextThread);
    // ...
}, [swrThread]);
```

**触发链**：新聊天握手时缓存预热了一份只含乐观用户消息的快照（`3a7b5620`），后续流式消息只更新组件 state，从不回写缓存。当生成结束时，`ThreadGenerationCacheSync` 给缓存打一个 `isGenerating` 标志的补丁，导致 `swrThread` 对象身份改变，effect 被重新执行，出现覆盖。

**修复**：在 `7bf5f5b5` 中，当快照与当前线程 ID 相同时，不再简单覆盖，而是通过 `deltaAccumulator` 找出被快照遗漏的活跃消息，并重新合并回去。

```typescript
// 修复代码（7bf5f5b5）
setCurrentThread(prev => {
    let merged = nextThread;
    if (prev && nextThread && prev.id === nextThread.id) {
        const known = new Set(nextThread.messages.map(m => m.id));
        const extras = prev.messages.filter(
            m => !known.has(m.id) && deltaAccumulator.hasMessage(m.id)
        );
        for (const extra of extras) {
            merged = mergeMessageIntoThread(merged!, extra);
        }
    }
    setActivePath((merged?.messages ?? []).map(m => m.id));
    rebuildMessageIndex(merged?.messages ?? []);
    currentThreadRef.current = merged ?? null;
    return merged;
});
```

### 问题 2：缺乏统一的状态合并规则，导致覆盖型修复仍可被击穿

**文件**: `src/components/ChatLayout.tsx`, 新引入 `src/lib/threadStateLedger.ts`

**问题**：`7bf5f5b5` 的个案修复依赖 `deltaAccumulator` 作为保护，但如果垃圾回收时机（如 `generation_completed` 清空 accumulator）或其他同步点在 accumulator 之前拿到快照，仍会再次出现丢失。更严重的是第二类症状（二轮灭史）没有被覆盖——当第二轮提交新用户消息时，缓存的乐观插入逻辑会复活第一轮的乐观占位符并吞掉真实消息。

**修复**：在 `6b0a1b90` 中引入了 `threadStateLedger.ts`，为线程状态迁移设定唯一规则：

> **不变量：快照要删除一条消息必须出示凭证** —— 该消息 ID 已被 tombstone（明确删除 / 回滚），或快照来自一次**发起时间晚于该消息最后活写入**的真实服务端 fetch（权威排除，例如版本切换）。其余情况一律只增不删。**缓存来源的对象（预热 / flag 补丁 / 切走回写）只允许合并元数据，禁止触碰消息数组。**

核心实现代码：

```typescript
// src/lib/threadStateLedger.ts (6b0a1b90 新增)
export function reconcileSnapshot(
    prev: ChatThreadWithMessages | null,
    snapshot: ChatThreadWithMessages,
    requestedAt: number,        // fetch 发起时间
): ChatThreadWithMessages {
    if (!prev || prev.id !== snapshot.id) return snapshot;
    const resultMessages = [...prev.messages];
    for (const msg of snapshot.messages) {
        const idx = resultMessages.findIndex(m => m.id === msg.id);
        if (idx !== -1) {
            resultMessages[idx] = msg;     // 更新已有消息
        } else {
            resultMessages.push(msg);      // 新增
        }
    }
    // 快照要移除消息必须满足条件
    const validDropIds = new Set([
        ...tombstones.getAll(),
        ...getMessagesWithLiveWriteOlderThan(requestedAt),
    ]);
    for (const msg of resultMessages) {
        if (!snapshot.messages.find(sm => sm.id === msg.id) && !validDropIds.has(msg.id)) {
            // 没有凭证，快照不能删 —— 保留此消息
        }
    }
    // ...
}
```

ChatLayout 中使用账本代替之前的整体替换和个案合并：

```typescript
// 新的 swrThread effect 逻辑（6b0a1b90）
const fetchStamp = (swrThread as FetchStampedThread).__fetchRequestedAt;
const isGenuineFetch = typeof fetchStamp === 'number' && fetchStamp !== lastAppliedFetchStampRef.current;
setCurrentThread(prev => {
    if (!prev) return swrThread;
    if (isGenuineFetch) {
        return reconcileSnapshot(prev, swrThread, fetchStamp);
    }
    // 缓存补丁：只同步元数据
    return applyCacheMetadata(prev, swrThread);
});
```

### 问题 3：activePath 覆盖导致后续更新被静默拒绝

**文件**: `src/components/ChatLayout.tsx`

**问题**：在覆盖发生时，`activePath` 被同步设置为快照的消息 ID 列表。如果快照丢失了流式消息，则该消息 ID 不在路径中，后续所有 WebSocket 的 `message_updated` / `delta` 事件会被守卫直接丢弃，消息永远无法恢复，形成不可自愈状态。

**修复**：`6b0a1b90` 同时修正了 `activePath` 的更新逻辑，切换为基于合并后的消息列表派生，而不是直接使用快照或事件中的路径。

```typescript
// 不再直接覆盖，而是基于合并结果派生
setActivePath((merged?.messages ?? []).map(m => m.id));
```

### 问题 4：缺少回归测试与持续性防护

**文件**: `.github/workflows/tests.yml`, `vitest.config.ts`, `CLAUDE.md`, `src/components/ChatLayout.tsx` (VanishGuard)

**问题**：CI 从未运行单元测试，导致多次修复在引入新问题的同时，老问题回归畅通无阻进入主分支。开发者也未收到任何告警。

**修复**：在 `47ffb231` 中加入了：

- **CI 测试**：`.github/workflows/tests.yml`，每个 push/PR 执行全量 vitest，线程状态账本的测试 `threadStateLedger.test.ts` 覆盖了所有历史事故模式。
- **VanishGuard 自愈 + 遥测**：在 ChatLayout 中加入守卫 effect，任何状态迁移无凭证丢失近期活跃消息时，自动恢复并上报 PostHog 事件 `thread_messages_vanish_guard_triggered`。

```typescript
// ChatLayout.tsx VanishGuard（47ffb231 添加）
const lost = findIllegitimatelyLostMessages(vanishGuardPrevRef.current, currentThread);
if (lost.length > 0) {
    console.error('[VanishGuard]', ...);
    posthog.capture(AnalyticsEvents.THREAD_MESSAGES_VANISH_GUARD_TRIGGERED, {
        thread_id: currentThread.id,
        lost_count: lost.length,
        lost_roles: lost.map(m => m.message.role).join(','),
    });
    setCurrentThread(cur => {
        if (!cur || cur.id !== currentThread.id) return cur;
        return restoreLostMessages(cur, lost);
    });
}
```

- **开发规范固化**：`CLAUDE.md` 添加“Thread Message State”不可协商的六条规则，禁止直接 `setCurrentThread(快照)`。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `7bf5f5b5` | 紧急修复：首轮消息消失，通过 deltaAccumulator 保护合并丢失的 live 消息；并修复隐藏窗口下动画卡死问题 |
| `6b0a1b90` | 彻底修复：引入 Thread State Ledger，建立以凭证为基础的合并规则，终结所有同类消息丢失问题；增加单元测试和 CDP 回归脚本 |
| `47ffb231` | 永久防护：添加 CI 强制测试，VanishGuard 自愈 + PostHog 遥测，CLAUDE.md 开发规范，修正旧测试用例和 vitest 配置 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **数据完整性丢失** | 严重 | 用户发送消息后，助手回复凭空消失，必须刷新页面才能看到 |
| **上下文破坏** | 严重 | 第二轮提交后，第一轮全部对话记录被清空，导致对话历史完全丢失 |
| **用户困惑与信任** | 高 | 用户以为助手未响应或系统出错，多次重复提问，丧失对产品的信任 |
| **开发体验** | 中 | 隐藏窗口下提交消息会卡死，需刷新页面（动画等待无限期阻塞） |
| **调试与回归** | 高 | 同类 bug 反复出现，消耗大量排查时间，且由于缺少测试与告警，回归长期未被发现 |

## 经验教训

### 1. 多来源状态必须由单一规则统一管理，禁止 ad-hoc 同步

当多个模块（组件 state、SWR、累加器、WebSocket 事件）各自负责更新同一份数据时，每一次“同步点”都是一颗未被发现的定时炸弹。修这类 bug 不能再加新的同步点，必须**收口成唯一的合并规则**。

**行动项**: 将所有状态更新路径迁移至 `threadStateLedger` 的接口，并添加代码审查规则，禁止绕开 ledger 直接调用 `setCurrentThread`。

### 2. “快照覆盖 live 状态”的写法一律有罪，除非能证明快照更新

任何请求返回的数据都可能是陈旧的，必须携带时间戳或版本号，由合并层进行版本比较，否则就是无证据的数据覆盖。

**行动项**: 建立通用的“带凭证快照”类型，强制所有异步获取的数据源包含 `requestedAt` 或类似字段；类型系统层面阻止普通快照直接赋值给核心状态。

### 3. 自愈兜底（Guard + 遥测）比“相信这次修对了”更可靠

VanishGuard 作为最后一道防线，能在未来的新回归发生时自动恢复消息并上报告警，用户在无感知的情况下避免数据丢失，开发者也能第一时间收到告警。

**行动项**: 对其他关键数据流（如文件系统状态、权限列表）推广类似的“自愈 + 追溯”守卫机制。

### 4. 没有 CI 跑测试的仓库，回归测试等于不存在

本事故的回归之所以能反复进 main，核心原因之一是 CI 从未运行已有的单元测试。测试需要被强制执行才能形成真正的防护。

**行动项**: 确保所有仓库的关键路径都有对应的 CI 步骤，且随项目演进持续维护测试文件。

## 预防措施

### 短期
- [x] 所有线程状态更新强制经过 `threadStateLedger`，禁止直接调用 `setCurrentThread`
- [x] 添加 `CLAUDE.md` 中的非协商规则，所有 AI/开发者会话需遵守
- [x] 在 ChatLayout 中加入 VanishGuard，自动恢复丢失消息并上报告警
- [x] 启用 GitHub Actions CI，每个 PR 运行全量 vitest（包括账本测试用例）

### 长期
- [ ] 将 `threadStateLedger` 模式推广至应用中其他多来源状态（如文件树、插件状态）
- [x] 实现 thread-entry 新鲜度 fence，旧缓存不能创建可提交的消息状态
- [x] 将 Retry/Edit 的 path replacement 收口为原子数据库事务
- [ ] 建立自动化的 E2E 流式消息回归测试，覆盖新聊天、多轮对话、窗口隐藏等场景
- [ ] 引入类型系统约束，要求快照必须携带 `requestedAt` 或 `version`，否则无法通过编译

## 相关文档

- `src/lib/threadStateLedger.ts` - 线程状态唯一合并规则（新增）
- `src/lib/threadStateLedger.test.ts` - 覆盖所有历史事故模式的单元测试
- `src/components/ChatLayout.tsx` - 主聊天界面，状态同步和 VanishGuard 所在地
- `src/pages/Main.tsx` - 新聊天提交动画超时修复
- `postmortem/011-thread-state-snapshot-clobber.md` - 同家族 PM-011 的事故分析（在 `47ffb231` 中添加）
- `scripts/e2e-chat-stream-regression.mjs` - CDP 回归测试脚本
- `.github/workflows/tests.yml` - 新增 CI 测试工作流
- `CLAUDE.md` - 开发者/ AI 会话强制规则
- `vitest.config.ts` - 测试配置修复
