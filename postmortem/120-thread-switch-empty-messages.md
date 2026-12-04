# Postmortem: 线程切换后消息列表空白

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-120 |
| **严重级别** | P1 - 高严重（核心聊天功能受损） |
| **影响范围** | 所有在聊天生成过程中或切换到曾访问过线程的用户；主要影响 `ChatLayout` 中线程切换后的消息列表展示 |
| **发生时间** | 2026-05-06 11:38 ~ 2026-05-06 11:50 |
| **持续时间** | 约 11 分钟 26 秒 |
| **修复 Commits** | 3 个 |

## 事故描述

本次事故表现为：用户在聊天线程之间切换后，目标线程的消息列表可能出现**空白**或显示为**过期快照**，尤其是在以下场景中更容易出现：

1. 从一个正在生成中的线程切换到另一个已访问过的线程；
2. 切换到一个 SWR 本地缓存中保存了旧数据、空数据，或未被正确刷新的线程；
3. 依赖 WebSocket 实时事件维护界面状态，但这些事件只更新了 React 本地状态 `currentThread`，并未同步更新对应的 SWR cache。

问题的核心在于：某次历史修改为每线程的 `useSWR` 配置加入了 `revalidateIfStale: false`，目的是保护新建聊天（new-chat handshake）期间的乐观消息不被覆盖。然而系统随后错误地假设“WebSocket 事件会替代 SWR 的重新拉取保持缓存新鲜”，但实际上 `ChatLayout` 中的 WebSocket handler 只更新了当前页面的 React state，并**没有调用 `mutate` 更新 SWR 缓存**。因此，线程切换时 UI 可能从一个陈旧甚至空的缓存快照渲染，且因为禁止 stale revalidation，不会自动恢复，最终导致用户看到消息列表空白。

该问题不涉及数据泄漏或数据安全，但会直接影响聊天可用性与用户对消息完整性的信任，故定级为 **P1**。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-06 11:38:38 +0800 | 首次修复：在线程切换时强制刷新目标线程缓存，避免空白消息列表 | `5a74b1ff` |
| 2026-05-06 11:48:38 +0800 | 回滚上述修复 | `b1b039d3` |
| 2026-05-06 11:50:04 +0800 | 重新应用修复，确认线程切换刷新逻辑为正确方向 | `8639ac7b` |

## 根因分析

### 核心问题：SWR 缓存与 React 本地状态源不一致

本事故的根因不是单点编码错误，而是**状态同步架构假设错误**：

- `currentThread` React state 会随着 WebSocket `message_added`、`message_delta`、`thread_updated` 等事件实时变化；
- 但线程页面的数据来源并不只有 `currentThread`，切换线程时还依赖每线程的 `useSWR` 缓存；
- 在 `revalidateIfStale: false` 的策略下，SWR 不会自动纠正陈旧缓存；
- 当用户切换到一个曾访问过的线程时，页面可能直接渲染该线程的旧 cache snapshot；
- 如果该 snapshot 恰好为空或缺少消息，UI 就会表现为“消息列表空白”。

换言之，这是一个**缓存失效策略与实时状态更新策略不一致**导致的可见性故障。

---

### 问题 1: 线程切换时仅在“生成中”才刷新，覆盖场景不完整

**文件**: `src/components/ChatLayout.tsx`

**问题**：  
原有逻辑只在 `threadStates.get(threadId)?.isLoading` 为真时才触发线程刷新。这意味着系统假设“只有目标线程正在生成时，切换过去才需要刷新数据”。但实际事故中，消息列表空白并不要求目标线程一定处于 generating 状态，只要 SWR 缓存陈旧或为空，而 WebSocket 又未回填 SWR cache，就可能出现空白。

因此，“仅对 generating 线程刷新”是一个**过窄的条件判断**，没有覆盖以下真实故障场景：

- 目标线程之前访问过，但 cache 为旧快照；
- 某个时刻事件监听按 `threadId` 过滤，导致未写入该线程的完整数据；
- 本地缓存曾被写入空数据或不完整数据；
- 切换发生时目标线程并未标记为 `isLoading`，但缓存仍不可信。

```typescript
// 问题代码
const targetThreadState = threadStates.get(threadId);
if (targetThreadState?.isLoading) {
    console.log('[ChatLayout] Target thread is generating, forcing refresh');
    (async () => {
        try {
            const freshThread = await fetchThread(threadId);
            if (freshThread) {
                mutate(`thread-${threadId}`, freshThread, { revalidate: false });
            }
        } catch (error) {
            console.error('[ChatLayout] Failed to refresh generating thread:', error);
        }
    })();
}
```

**修复**：  
修复后改为**在线程切换时一律强制刷新目标线程**，不再依赖 `isLoading` 判断。这样可以确保每次切换都以服务端最新数据覆盖潜在陈旧缓存，从根本上解决“目标线程缓存不新鲜但又不自动 revalidate”的问题。

同时移除了 `threadStates` 的依赖，减少了业务逻辑对额外状态源的耦合。

```typescript
// 修复代码
const isNewChatHandshake = window.__pendingNewChatSubmit?.threadId === threadId;
if (!isNewChatHandshake) {
    (async () => {
        try {
            const freshThread = await fetchThread(threadId);
            if (freshThread && threadIdRef.current === threadId) {
                mutate(`thread-${threadId}`, freshThread, { revalidate: false });
            }
        } catch (error) {
            console.error('[ChatLayout] Failed to refresh thread on switch:', error);
        }
    })();
}
```

---

### 问题 2: 关闭 stale revalidation 后，没有建立等价的缓存更新机制

**文件**: `src/components/ChatLayout.tsx`

**问题**：  
从 commit 注释可知，历史变更中曾为每线程 SWR 配置加入 `revalidateIfStale: false`，目的是防止新建聊天时的乐观用户消息被服务端旧数据覆盖。这本身是一个合理目标，但它引入了一个新的前提：**系统必须在其他路径上显式保证缓存刷新**。

事故的关键在于，代码注释和设计假设认为 WebSocket 事件会让缓存保持最新，但实际上 WebSocket handler 仅更新 `currentThread` React state，**从未 mutate SWR cache**。因此一旦用户切换线程，UI 回到 SWR 数据源时，就会重新暴露旧快照问题。

虽然本次 diff 没有展示 WebSocket handler 的完整代码，但修复注释已经明确指出这一点：

```typescript
// 修复代码
// Force-refresh thread data on every thread switch.
// Why: WebSocket handlers (message_added, message_delta, thread_updated) update
// currentThread React state but NEVER mutate the SWR cache. Combined with
// revalidateIfStale: false, SWR returns whatever cached snapshot it has — which
// may be stale or even empty (e.g., from a prior session, or from a window
// when the listener was filtering events by threadId). Without this refresh,
// switching mid-generation from A to B can render B with missing messages.
```

**修复**：  
修复方案不是立即重写整个实时状态同步机制，而是在用户可感知的临界点——**线程切换**——执行一次强制拉取并 `mutate`，将 SWR 缓存重新对齐到服务端真实状态。这是一个低风险、直接、可验证的修复。

```typescript
// 修复代码
const freshThread = await fetchThread(threadId);
if (freshThread && threadIdRef.current === threadId) {
    mutate(`thread-${threadId}`, freshThread, { revalidate: false });
}
```

这使得：
- SWR 的“禁止自动 stale revalidation”策略得以保留；
- 新建聊天乐观消息的保护逻辑不被破坏；
- 已存在线程在切换时得到显式缓存刷新。

---

### 问题 3: 新建聊天握手场景需要特殊保护，否则会破坏 optimistic UI

**文件**: `src/components/ChatLayout.tsx`

**问题**：  
首次修复时，团队意识到不能简单地对所有场景一律拉取覆盖，否则会破坏新建聊天流程中的 optimistic message。也就是说，本次故障暴露的不只是“缓存没刷新”，还反映出系统中存在**两个相互冲突的正确性目标**：

1. 老线程切换时需要强制刷新，避免空白消息列表；
2. 新建线程握手期间不能立刻 re-fetch 覆盖本地乐观消息。

如果不区分这两类场景，就会从一个问题修复成另一个问题。

**修复**：  
修复中加入了对 `window.__pendingNewChatSubmit?.threadId === threadId` 的判断，显式跳过 new-chat handshake 场景。此外，代码注释也说明该逻辑仅在 `prevThreadIdRef.current !== threadId` 时执行，因此不会影响初始挂载流程。

```typescript
// 修复代码
const isNewChatHandshake = window.__pendingNewChatSubmit?.threadId === threadId;
if (!isNewChatHandshake) {
    (async () => {
        try {
            const freshThread = await fetchThread(threadId);
            if (freshThread && threadIdRef.current === threadId) {
                mutate(`thread-${threadId}`, freshThread, { revalidate: false });
            }
        } catch (error) {
            console.error('[ChatLayout] Failed to refresh thread on switch:', error);
        }
    })();
}
```

这是一种典型的“局部豁免”修复：  
在大多数线程切换场景中恢复一致性，在少数依赖 optimistic UI 的握手场景中保留原有保护。

---

### 问题 4: 异步刷新结果缺少线程归属校验，可能写回错误目标

**文件**: `src/components/ChatLayout.tsx`

**问题**：  
在被回滚前的旧逻辑中，`fetchThread(threadId)` 完成后只要拿到 `freshThread` 就直接 `mutate`，没有检查用户在请求返回前是否又切换到了别的线程。虽然这不是本次事故的直接触发条件，但它是修复中顺手补强的重要并发正确性问题。

```typescript
// 问题代码
const freshThread = await fetchThread(threadId);
if (freshThread) {
    mutate(`thread-${threadId}`, freshThread, { revalidate: false });
}
```

在快速切换线程时，异步请求存在竞态条件：
- 用户从线程 A 切到 B，触发 B 的刷新；
- 刷新请求尚未返回时，用户又切到 C；
- 若不校验当前线程，B 的结果可能在不合适的时机写回。

虽然 `mutate` 的 key 仍是 `thread-${threadId}`，不会直接污染别的线程 key，但加入归属校验可以避免在已离开目标线程后继续执行无意义刷新，也使修复行为更符合“只处理当前有效切换”的预期。

**修复**：  
通过 `threadIdRef.current === threadId` 增加异步返回时的线程一致性校验，仅在当前仍停留于该线程时才写回缓存。

```typescript
// 修复代码
const freshThread = await fetchThread(threadId);
if (freshThread && threadIdRef.current === threadId) {
    mutate(`thread-${threadId}`, freshThread, { revalidate: false });
}
```

---

### 问题 5: 修复过程中的回滚与重放反映出变更信心不足

**文件**: `src/components/ChatLayout.tsx`

**问题**：  
在 11:38 首次提交修复后，11:48 立即发生了完整回滚，随后 11:50 又重新应用修复。这说明当时对修复影响面、与 new-chat handshake 的交互关系、以及是否会引入副作用的判断存在不确定性。

```typescript
// 回滚后恢复的旧代码
import { threadStates } from '@/lib/threadState';

// Refresh thread data if generating
const targetThreadState = threadStates.get(threadId);
if (targetThreadState?.isLoading) {
    console.log('[ChatLayout] Target thread is generating, forcing refresh');
    (async () => {
        try {
            const freshThread = await fetchThread(threadId);
            if (freshThread) {
                mutate(`thread-${threadId}`, freshThread, { revalidate: false });
            }
        } catch (error) {
            console.error('[ChatLayout] Failed to refresh generating thread:', error);
        }
    })();
}
```

**修复**：  
最终通过再次 reapply，确认“在线程切换时强制刷新、但跳过 new-chat handshake”是正确策略。回滚和重放本身不是 bug，但暴露出：

- 缺乏足够覆盖线程切换/新建聊天握手组合场景的测试；
- 对 SWR 与实时状态交互缺少可验证的设计约束；
- 修改依赖注释和人工推理，缺乏自动化回归保障。

```typescript
// 最终确认的修复代码
const isNewChatHandshake = window.__pendingNewChatSubmit?.threadId === threadId;
if (!isNewChatHandshake) {
    (async () => {
        try {
            const freshThread = await fetchThread(threadId);
            if (freshThread && threadIdRef.current === threadId) {
                mutate(`thread-${threadId}`, freshThread, { revalidate: false });
            }
        } catch (error) {
            console.error('[ChatLayout] Failed to refresh thread on switch:', error);
        }
    })();
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `5a74b1ff` | fix(chat): refresh thread cache on switch to avoid empty messages |
| `b1b039d3` | Revert "fix(chat): refresh thread cache on switch to avoid empty messages" |
| `8639ac7b` | Reapply "fix(chat): refresh thread cache on switch to avoid empty messages" |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **消息列表空白** | 高 | 用户切换到某些线程后，历史消息可能完全不显示 |
| **消息不完整/过期** | 高 | 页面可能渲染陈旧缓存快照，导致消息缺失或不是最新状态 |
| **生成中线程可见性异常** | 中 | 在跨线程切换过程中，用户更容易看到目标线程内容未刷新 |
| **交互信任下降** | 中 | 用户会误以为消息丢失、线程损坏或同步失败 |
| **新建聊天流程风险** | 低 | 不当修复可能覆盖 optimistic message，因此需要特殊豁免逻辑 |

## 经验教训

### 1. 禁用自动 revalidation 时，必须同时定义“谁来保证缓存新鲜”

`revalidateIfStale: false` 不是单独可落地的策略，它必须配套一个明确、可验证的缓存更新机制。仅依赖“理论上 WebSocket 会保持状态最新”的隐式假设是不够的，尤其当 WebSocket 实际只更新 React 本地 state，而不更新 SWR cache 时，会形成两个彼此脱节的数据源。

**行动项**: 为所有关闭自动 revalidation 的数据源建立配套规范，明确由哪个事件、在哪个时机、通过什么 API 更新缓存。

### 2. 不要让同一份业务数据同时依赖多个不同步的状态源

本事故中，线程数据同时存在于：
- SWR cache
- `currentThread` React state
- `threadStates` 辅助状态

当这些状态源缺乏统一的同步约束时，线程切换、页面重渲染和异步事件就会暴露出不一致。系统看似“平时能工作”，但在切换时会出现空白、回退、闪现等问题。

**行动项**: 评估 `ChatLayout` 的状态模型，统一线程数据的单一事实来源（single source of truth），减少“缓存 + 本地状态 + 派生状态”并存但不同步的情况。

### 3. 线程切换属于高风险交互，必须有专门的集成测试

线程切换涉及缓存命中、异步请求返回顺序、WebSocket 增量更新、乐观消息保护等多个机制叠加。单元测试很难覆盖这类问题，必须通过集成测试或 E2E 测试模拟真实的交互顺序。

本次出现“修复 → 回滚 → 重上”的过程，正说明团队在发布前缺乏足够信心，而这种信心本应来自自动化验证，而不是人工判断。

**行动项**: 增加“线程 A 生成中切到线程 B，再切回 A / 新建线程 / 已访问线程”的集成测试矩阵。

## 预防措施

### 短期
- [ ] 为 `ChatLayout` 增加线程切换场景的集成测试，覆盖“已访问线程缓存为空/过期”的情况
- [ ] 审查所有 WebSocket handler，确认哪些只更新 React state、哪些同时应 `mutate` SWR cache
- [ ] 在线程切换时增加调试日志，记录 cache 命中、fetch 触发、mutate 成功与线程一致性校验结果
- [ ] 为 `window.__pendingNewChatSubmit` 相关逻辑补充测试，确保 new-chat handshake 不被刷新覆盖

### 长期
- [ ] 重构聊天线程数据层，统一 SWR cache 与实时事件更新机制，避免双状态源漂移
- [ ] 建立“实时数据 + 缓存策略”设计规范：凡禁用自动 revalidation，必须提供等价补偿机制
- [ ] 将线程切换、生成中切换、new-chat handshake 纳入标准 E2E 回归测试套件
- [ ] 减少对全局窗口变量和隐式状态条件的依赖，改为显式状态机或集中式数据流管理

## 相关文档

- `src/components/ChatLayout.tsx` - 本次事故的主要修复文件，包含线程切换、缓存刷新、new-chat handshake 保护逻辑
- `@/lib/threadState` - 旧逻辑依赖的线程生成状态来源，本次修复中被移除使用
- `window.__pendingNewChatSubmit` - 新建聊天握手期间用于保护 optimistic message 的全局状态入口