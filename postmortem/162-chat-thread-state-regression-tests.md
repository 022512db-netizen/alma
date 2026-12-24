# Postmortem: 聊天线程状态事件锁定与回归测试

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-162 |
| **严重级别** | P1 - 严重 (线程状态回归风险) |
| **影响范围** | 所有涉及聊天线程切换、并发生成与消息流更新的用户 |
| **发生时间** | 2026-07-22 |
| **持续时间** | 约 0 天 (同日完成锁定与回归防御) |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故实际是对过去一年中反复出现的**线程状态 P0 系列问题**的终局性加固。尽管单个故障已在早前被逐次修补（PM-012、PM-013、PM-025、PM-029、PM-034），但由于核心逻辑**内联在组件事件处理器与副作用中**，无法进行单元测试，导致每次修复后都存在被后续改动**无形回归**的风险。典型表现包括：

- **消息跨线程污染**：切换线程时，一个线程的消息片段显示在另一个线程中
- **首轮消息消失**：新对话的首条用户 / 助手消息在重新进入时丢失
- **版本切换覆盖**：切换线程后，后台流式更新依然写入 UI，导致历史版本被当前数据覆盖
- **权限卡片分离**：工具权限请求在流式传输中途不显示，直到下一次完整刷新才出现
- **子代理消息错位**：Task 工具的子代理消息显示在错误的父消息下，或直接消失
- **UI 闪烁与状态残留**：切换线程时出现视觉闪烁、已消失的消息再次闪现

上述问题均源于同一类脆弱的实现模式：**关键决策逻辑散布在多处，且以内联表达式反复推导相同的条件**。本次修复通过将**事件门控逻辑**与**快照合并决策**提取为纯函数，并配套 39 个具有事故追溯能力的回归测试，从架构层面关闭了该类缺陷的再生通道。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-22 16:33 | 提取并锁定线程状态协调核心：`decideSnapshotApplication` 与 `isGenuineEntryFetch`，覆盖 A1/A2/A4/A5/E2 等历史回归场景 | `4ef3f828` |
| 2026-07-22 16:53 | 提取并锁定实时事件门控函数：`isTurnCompletionTransition`、`isInActivePath`、`filterSubagentsByParentMessage`、`shouldApplyStreamingMessageUpdate`，覆盖 PM-012/013/025/029/034 | `c8f1ad84` |

## 根因分析

### 核心问题：缺乏可测试性的内联决策逻辑

线程状态管理中，多个关键判断（何时接受流式更新、何时过滤子代理、何时将快照合并或丢弃）直接写在 `ChatLayout.tsx` 的 `useEffect`、事件处理器和条件分支中。这些逻辑高度依赖运行时上下文（`activePathRef`、`isAccumulating`、`fetchStamp`、`isNewChatHandshake` 等），且多次重复出现，无法通过单元测试验证正确性。任何一次“优化”或“重构”都可能意外修改其中一个条件，导致特定场景退化为已知事故。

### 具体问题分解

#### 问题 1: 快照合并决策内联导致线程状态消失与覆盖 (PM-A1/A2/A4/A5)

**文件**: `src/components/ChatLayout.tsx`

原有的 SWR 缓存对象与实时状态的合并路径（reconcile / block / cache-metadata）完全依赖内联 `if/else` 分支，且判断条件涉及多个标志位。一旦标志位顺序或逻辑被改动，就会出现：

- 新线程的第一条消息被旧快照覆盖（A1）
- 切换线程后返回时历史消息消失（A2）
- 预热的乐观消息在重新进入时被阻断（A4/A5）

**问题代码**:

```typescript
// 原 ChatLayout.tsx 中的内联决策（逻辑分散在多个变量和分支）
const fetchStamp = (swrThread as FetchStampedThread).__fetchRequestedAt;
const entryFence = threadEntryFenceRef.current!;
const isCurrentEntryFetch = isFreshThreadEntrySnapshot(swrThread.id, threadId, fetchStamp, entryFence.stamp);
const isGenuineFetch = isCurrentEntryFetch && fetchStamp !== lastAppliedFetchStampRef.current.get(threadId!);
const isNewChatHandshake = isActiveNewChatHandshake(threadId, entryFence.stamp, swrThread);
setCurrentThread(prev => {
    if (isGenuineFetch) {
        // 合并快照
    } else if (!prev && !isNewChatHandshake) {
        // 阻断
    } else {
        // 仅应用元数据
    }
});
```

**修复**: 将决策提取为纯函数 `decideSnapshotApplication`，接收三个明确输入（`isGenuineFetch`、`hasLiveState`、`isNewChatHandshake`），返回单一决策字符串。`ChatLayout` 仅调用该函数并按结果执行对应分支，不再自行推导。

```typescript
// 新增 src/lib/threadStateLedger.ts
export function decideSnapshotApplication(input: {
    isGenuineFetch: boolean;
    hasLiveState: boolean;
    isNewChatHandshake: boolean;
}): SnapshotApplication {
    if (input.isGenuineFetch) return 'reconcile';
    if (!input.hasLiveState && !input.isNewChatHandshake) return 'block';
    return 'cache-metadata';
}

// ChatLayout.tsx 修复后
const decision = decideSnapshotApplication({
    isGenuineFetch,
    hasLiveState: prev != null,
    isNewChatHandshake
});
if (decision === 'reconcile') {
    merged = reconcileSnapshot(prev, swrThread, fetchStamp!).thread;
} else if (decision === 'block') {
    merged = prev; // 保持加载态
} else {
    merged = applyCacheMetadata(prev, swrThread);
}
```

#### 问题 2: 生成完成事件误判重置广播 (PM-012)

**文件**: `src/components/Chat.tsx` 或相关事件处理器

在 AI 重新生成时，服务端会发送 `thread_generating: false, reason: 'reset'` 广播来解除 UI 锁定。原有条件仅检查 `isGenerating === false`，将 `reset` 也视为一次完整的生成完成，进而执行副作用（清除重试消息 ID 等），导致 50ms 内隐藏消息的闪烁 Bug。

```typescript
// 原始内联判断（推测，实际分布在事件处理器中）
if (data.isGenerating === false) {
    // 执行完成副作用（清除 retryingMessageId 等）
}
```

**修复**: 提取 `isTurnCompletionTransition`，仅当 `isGenerating === false` 且 `reason !== 'reset'` 时才视为真正的完成。

```typescript
// src/lib/threadEventGates.ts
export function isTurnCompletionTransition(event: {
    isGenerating: boolean;
    reason?: string;
}): boolean {
    if (event.isGenerating) return false;
    return event.reason !== 'reset';
}
```

#### 问题 3: 活跃路径过滤在未建立时错误拒绝 (PM-013 / PM-025)

**文件**: 多处事件处理器

原逻辑重复出现 `activePathRef.current.set.size > 0 && !activePathRef.current.set.has(messageId)` 这一模式。但当 `set` 为空时（表示路径尚未建立），该表达式返回 `false`，从而**不执行过滤**，这本是正确的。然而在多处位置，开发者有时会遗忘 `size > 0` 的前置检查，直接使用 `!activePathRef.current.set.has(id)`，导致空集时拒绝所有消息。

```typescript
// 常见内联写法（有时缺少 size > 0 的守卫）
if (activePathRef.current.set.size > 0 && !activePathRef.current.set.has(deltaPayload.messageId)) {
    return; // 丢弃
}
```

**修复**: 提取 `isInActivePath`，将“空集允许一切”作为硬规则。

```typescript
// src/lib/threadEventGates.ts
export function isInActivePath(activeSet: Set<string>, messageId: string): boolean {
    if (activeSet.size === 0) return true; // 未建立，允许所有
    return activeSet.has(messageId);
}

// 调用处统一替换
if (!isInActivePath(activePathRef.current.set, deltaPayload.messageId)) {
    return;
}
```

#### 问题 4: 子代理消息在消息列表未就绪时被全部丢弃 (PM-029 #5)

**文件**: `src/components/ChatLayout.tsx`

之前的修复增加了对子代理消息 `parentMessageId` 的校验，以防止跨线程污染。但当线程消息尚未加载（`currentMessages` 为空或未定义）时，所有子代理都会因为“找不到父消息”而被过滤掉，导致刚进入线程时正确的子代理也无法显示。

```typescript
// 危险的内联过滤
const currentMessageIds = new Set(currentMessages.map(m => m.id));
const validSubagents = accumulatorSubagents.filter(s =>
    currentMessageIds.has(s.parentMessageId)
);
```

**修复**: `filterSubagentsByParentMessage` 函数仅在传入有效 ID 集合时才执行过滤，否则返回全量子代理。

```typescript
// src/lib/threadEventGates.ts
export function filterSubagentsByParentMessage(
    subagents: SubagentMessage[],
    loadedMessageIds: Set<string> | null
): SubagentMessage[] {
    if (!loadedMessageIds) return subagents; // 未加载，不丢弃任何子代理
    return subagents.filter(s => loadedMessageIds.has(s.parentMessageId));
}
```

#### 问题 5: 流式消息更新中关键元数据变更被跳过 (PM-034 #1)

**文件**: `src/components/ChatLayout.tsx`

在流式传输结束后，后端会再推送一次 `message_updated` 以供合并元数据（token 用量、记忆操作等）和可能新增的工具部件（如权限请求卡片）。原逻辑定义了一个冗长的内联条件，试图判断是否有“重要变化”，但遗漏了**部件数量增加**和**工具状态迁移**的检测。这导致权限卡片在流式结束后无法立即出现在 UI 中，必须手动刷新。

```typescript
// 原内联判断（简示，实际包含繁杂的 metadata 字段检查）
const hasImportantMetadata = Boolean(metadata?.usage || metadata?.turnEndReason ...);
const hasPartCountChange = updatedParts.length !== previousParts.length;
// ... 缺少对 toolStateChange 的有效检查
if (!hasImportantMetadata && !hasPartCountChange && !hasToolStateChange) {
    return; // 错误地跳过了权限卡片更新
}
```

**修复**: `shouldApplyStreamingMessageUpdate` 将三类关键信号（重要元数据、部件数量变化、工具状态转移）集中为统一的纯函数判断，并在调用前保存对比快照。

```typescript
// src/lib/threadEventGates.ts
export function shouldApplyStreamingMessageUpdate(criteria: {
    metadata?: Record<string, unknown> | null;
    updatedParts: MessagePart[];
    previousParts: MessagePart[];
    previousSnapshotId?: string | null;
}): boolean {
    // 检查关键元数据变化
    const metadata = criteria.metadata;
    if (metadata && (metadata.usage || metadata.turnEndReason || metadata._stuckStateFixed || ...)) return true;
    // 检查部件数量变化
    if (criteria.updatedParts.length !== criteria.previousParts.length) return true;
    // 检查工具状态变化
    const prevStates = collectToolStates(criteria.previousParts);
    for (const part of criteria.updatedParts) {
        if (isToolPart(part) && prevStates.get(part.toolCallId) !== part.state) return true;
    }
    return false;
}
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始架构设计 | 线程状态管理的大量决策逻辑以内联形式散布在组件内部，缺乏可测试性和复用性 |
| 历史修复的脆弱性 | 各次 P0 事故的修复均针对具体代码位置，未将核心规则固化到可独立验证的单元中 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `4ef3f828` | **主要修复**：提取快照合并决策 `decideSnapshotApplication` 与 `isGenuineEntryFetch`，添加 14 个回归测试，覆盖 A1、A2、A4/A5、E2 等历史场景 |
| `c8f1ad84` | **主要修复**：提取实时事件门控函数（完成判断、活跃路径、子代理过滤、流式更新条件），添加 25 个回归测试，锁定 PM-012/013/025/029/034 不再发生 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **消息丢失** | 严重 | 首轮消息在切换后消失，或新回合清除旧回合内容 |
| **数据覆盖** | 严重 | 切换线程后历史对话被后台流式输出覆盖 |
| **权限请求丢失** | 严重 | 工具权限卡片在流式完成后不显示，用户无法批准 |
| **数据泄漏** | 高 | 子代理消息误显示在其他线程中 |
| **视觉闪烁** | 中 | 重新生成时消息短暂隐藏，UI 闪烁 |
| **状态残留** | 低 | 切换线程时残留旧线程的 Todo 项目或消息片段 |

## 经验教训

### 1. 关键决策逻辑必须提取为纯函数并独立测试

任何影响线程生命周期、流式更新、状态合并的判断条件，都不应仅作为内联表达式存在于组件中。提取到纯函数并配套全面的单元测试，是防止修复回归的唯一可靠手段。本次在 `threadStateLedger` 和 `threadEventGates` 中的重构证实了这一点：仅通过重新引入历史 Bug 的代码，对应的测试用例就会失败。

**行动项**: 审查所有与线程状态、流式处理相关的组件，识别并提取可单元测试的纯函数决策点。

### 2. “全局存储，本地过滤” 需要明确的加载态边界

对于异步推送的子代理、权限请求等数据，何时允许过滤、何时必须全量保留，取决于下游数据（如线程消息）是否已加载。内联实现容易在加载态处理上犯错。应将加载态判断封装在具有明确语义的函数中（如 `filterSubagentsByParentMessage`），并确保其对空输入有安全默认行为。

**行动项**: 为所有依赖加载状态的过滤器建立标准模式：`function filterX(data, ready: boolean, criteria)`，当 ready 为 false 时返回原始数据。

### 3. 流式更新合并应建立在稳定的比较快照上

`message_updated` 在流式期间可能被多次调用，必须在执行合并之前捕获当前状态，否则合并后的前后对比将永远相等，导致关键更新被跳过。这要求比较逻辑的输入必须显式定义“前态”，而非依赖可变对象。

**行动项**: 在 `deltaAccumulator` 和所有合并点强制要求传入 `previousParts`、`previousSnapshotId` 等不可变快照。

### 4. React 中的激活路径语义必须统一

`activePath` 的空状态和非空状态应具有确定的行为：空代表“尚未建立，接受一切”，非空代表“严格过滤”。多处内联复制粘贴容易遗漏空集守卫，造成随机丢失。统一到一个 `isInActivePath` 函数避免了不一致。

**行动项**: 将所有对 `activePathRef` 的直接访问替换为 `isInActivePath`，并在 ESLint 中禁止直接使用 `.has()`。

## 预防措施

### 短期

- [ ] 对 `threadStateLedger.ts` 和 `threadEventGates.ts` 的运行时代码进行回归验证：在热更新应用中通过手动触发 PM-012/025/029/034 的复现路径，确认问题不再出现
- [ ] 在 CI 中加入针对这些门控函数的变异测试（Mutation Testing），确保新增测试能捕获故意引入的回归
- [ ] 审查所有 `ChatLayout.tsx` 和 `Chat.tsx` 中仍保留的内联条件，评估是否还有可提取的决策点

### 长期

- [ ] 将线程状态管理完全迁移到基于状态机的架构，用显式状态迁移替代隐式的标志位组合
- [ ] 实现 E2E 测试框架，覆盖线程切换、并发生成、断网重连等真实用户场景
- [ ] 建立“事故回归单元测试”准则：每个 P1 或更低级的事故修复都必须包含至少一个直接重现该事故的测试用例，并存入对应的门控模块

## 架构建议

### 推荐的事件处理与状态合并模式

```
WS 事件 / SWR 推送
        │
        ├─ 纯函数判断（threadEventGates/threadStateLedger）
        │   ├─ isTurnCompletionTransition
        │   ├─ isInActivePath
        │   ├─ filterSubagentsByParentMessage
        │   └─ shouldApplyStreamingMessageUpdate
        │
        └─ 组件根据决策执行对应动作
               │
               └─ 更新 UI / 保持加载态 / 丢弃过期数据
```

## 相关文档

- `src/components/ChatLayout.tsx` - 主要前端修改点，消息调度、状态合并与 UI 渲染的核心组件
- `src/pages/Chat.tsx` - WebSocket 事件处理入口，部分内联逻辑替换
- `src/lib/threadStateLedger.ts` - 快照决策函数 `decideSnapshotApplication`、`isGenuineEntryFetch` 及历史恢复工具
- `src/lib/threadEventGates.ts` - 实时事件门控函数集合（完成判断、活跃路径、子代理过滤、流式更新条件）
- `src/lib/threadStateLedger.test.ts` - 快照决策与合并的 14 组回归测试，覆盖 A1/A2/A4/A5/E2 等场景
- `src/lib/threadEventGates.test.ts` - 事件门控的 25 组回归测试，直接对应 PM-012/013/025/029/034 事故