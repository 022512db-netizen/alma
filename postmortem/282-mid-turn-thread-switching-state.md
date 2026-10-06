# Postmortem: 切换线程中途的界面状态问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-282 |
| **严重级别** | P2 - 中等（用户可见界面状态错误） |
| **影响范围** | 所有在 AI 生成期间切换线程并返回的用户，影响滚动位置恢复与模型选择器一致性 |
| **发生时间** | 2026-10-06 10:46 ~ 2026-10-06 13:12 (+0800) |
| **持续时间** | 约 2 小时 26 分钟（修复窗口） |
| **修复 Commits** | 2 个 |

## 事故描述

当用户在对话生成中途切换到其他线程并返回后，界面状态出现两类不一致：

1. **滚动位置错误**：重新进入一个仍在生成回复的线程时，虚拟列表停留在顶部附近，而不是固定在底部跟随新输出。用户必须手动滚动到底部。
2. **模型选择器回退**：用户在某个线程选择新模型后发起请求，在生成期间切换到其他线程再返回，模型选择器会恢复为旧模型；若用户直接发送下一条消息，系统会静默使用旧模型，与用户当前选择不一致。

这两类问题均由“线程切换中途的界面状态”管理缺陷导致。问题通过 Discord #bug-report 由用户 Hileb 报告。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-06 10:46 | fix(model): a model picked for a turn survives switching threads mid-turn (Discord #bug-report: Hileb — switching back to a conversation showed the old model in the picker, and the next send silently used it) | `5e82c00c` |
| 2026-10-06 13:12 | fix(scroll): a thread re-entered mid-turn opens at the bottom, not stuck near the top (Discord #bug-report: Hileb) | `2a112755` |

注：上表按实际提交时间排序。

## 根因分析

### 问题 1: 滚动 pin 状态未按线程隔离，且单消息首屏路径不触发重定位

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：`pinDisengagedRef` 是一个组件级 ref，在组件生命周期内跨线程存活。它的语义是“用户是否已经主动向上滚动，从而解除自动跟随底部”。但线程切换时没有重置该标志：如果用户在旧线程中向上滚动过，新线程会自动继承 `true`，导致新线程打开时不会自动跟随自己的流式输出。

此外，当线程通过单消息路径挂载（`initialTopMostItemIndex` 会跳过初始底部滚动）后，如果之后一次性收到完整历史消息，Virtuoso 会保持列表顶部位置，而不会滚动到底部。冷切换到正在运行的线程时，实时消息可能先于历史记录返回，因此界面会在顶部卡住。

```typescript
// 修复前（相关状态）
// 该 ref 属于组件实例，不随线程切换重置
const pinDisengagedRef = useRef(false);
// 没有 entryRef，也没有针对“单消息挂载后批量历史到达”的重定位逻辑
```

**修复**：新增 `entryRef`，按 `scrollKey` 追踪当前线程入口，并在线程切换时复位 `pinDisengagedRef`。对于“单消息挂载后批量历史到达”的情况，通过 `useLayoutEffect` 检测消息数量从 1 跳至至少 3 条，并主动滚动到底部。

```typescript
// 修复代码
const entryRef = useRef<{ key?: string; length: number; singleMount: boolean }>({ length: 0, singleMount: false });
useLayoutEffect(() => {
    const entry = entryRef.current;
    const length = messages.length;
    if (entry.key !== scrollKey || entry.length === 0) {
        if (entry.key !== scrollKey) pinDisengagedRef.current = false;
        entryRef.current = { key: scrollKey, length, singleMount: length === 1 };
        return;
    }
    if (entry.singleMount && length >= entry.length + 2 && !pinDisengagedRef.current) {
        entry.singleMount = false;
        virtuosoRef.current?.scrollToIndex({ index: 'LAST', align: 'end' });
    }
    entry.length = length;
}, [scrollKey, messages.length]);
```

### 问题 2: 模型持久化发生太晚，客户端忽略生成开始事件中的模型信息

**文件**: `electron/server.ts`, `src/components/ChatLayout.tsx`, `src/components/ThreadGenerationCacheSync.tsx`

**问题**：服务端之前只在 `executeGeneration` 内部较深的位置才持久化 `thread.model`，而这一过程发生在 10–25 秒的预流式准备之后。在“标记生成中”这一写入中，第一个生成入口没有同时写入模型。客户端在收到 `thread_generating` 广播时也完全忽略其中携带的 `model`。因此，在用户选择新模型后立即切换到其他线程时，离开线程可能把旧模型快照写回 SWR 缓存；当用户返回时，选择器会重新同步到旧模型，下一次发送默认使用旧模型。

具体服务端代码：

```typescript
// 修复前（第一处：初始生成入口）
databaseService.updateThread(threadId, { isGenerating: true });
this.broadcastThreadSync('thread_generating', { id: threadId, isGenerating: true, model });
```

```typescript
// 修复前（第二处：另一生成/重生成入口）
databaseService.updateThread(threadId, { isGenerating: true, ...(opts?.ephemeralModel ? {} : { model }) });
this.broadcastThreadSync('thread_generating', { id: threadId, isGenerating: true, model });
```

前端 `ThreadGenerationCacheSync` 之前也只处理 `isGenerating`：

```typescript
// 修复前
const threadData = message.data as { id: string; isGenerating: boolean };
if (!threadData?.id) return;
void mutate(
    `thread-${threadData.id}`,
    (current: ChatThreadWithMessages | undefined) => {
        if (!current) return current;
        if (current.isGenerating === threadData.isGenerating) return current;
        return { ...current, isGenerating: threadData.isGenerating };
    },
    { revalidate: false }
);
```

**修复**：在标记生成中的同一写入中持久化模型（临时 `ephemeralModel` 除外），并在广播中携带模型和 `ephemeralModel` 标志。前端缓存同步组件和 `ChatLayout` 都根据 `thread_generating` 更新当前线程的 `model`。

服务端修复：

```typescript
// 修复后（第一处）
databaseService.updateThread(threadId, { isGenerating: true, ...(opts?.ephemeralModel ? {} : { model }) });
this.broadcastThreadSync('thread_generating', { id: threadId, isGenerating: true, model, ...(opts?.ephemeralModel ? { ephemeralModel: true } : {}) });
```

```typescript
// 修复后（第二处）
this.broadcastThreadSync('thread_generating', {
    id: threadId,
    isGenerating: true,
    model,
    ...(opts?.ephemeralModel ? { ephemeralModel: true } : {}),
});
```

`ChatLayout` 新增对 `thread_generating` 的处理：

```typescript
if (message.type === 'thread_generating') {
    const genData = message.data as { id?: string; isGenerating?: boolean; model?: string; ephemeralModel?: boolean };
    if (genData.id !== threadId || !genData.isGenerating || genData.ephemeralModel || !genData.model) return;
    const model = genData.model;
    setCurrentThread(prev => (prev && prev.id === genData.id && prev.model !== model ? { ...prev, model } : prev));
    return;
}
```

`ThreadGenerationCacheSync` 修复：

```typescript
// 修复后
const threadData = message.data as { id: string; isGenerating: boolean; model?: string; ephemeralModel?: boolean };
if (!threadData?.id) return;
const model = threadData.isGenerating && !threadData.ephemeralModel ? threadData.model : undefined;
void mutate(
    `thread-${threadData.id}`,
    (current: ChatThreadWithMessages | undefined) => {
        if (!current) return current;
        const modelChanged = !!model && current.model !== model;
        if (current.isGenerating === threadData.isGenerating && !modelChanged) return current;
        return { ...current, isGenerating: threadData.isGenerating, ...(modelChanged ? { model } : {}) };
    },
    { revalidate: false }
);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `5e82c00c` | fix(model): a model picked for a turn survives switching threads mid-turn (Discord #bug-report: Hileb — switching back to a conversation showed the old model in the picker, and the next send silently used it) |
| `2a112755` | fix(scroll): a thread re-entered mid-turn opens at the bottom, not stuck near the top (Discord #bug-report: Hileb) |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **滚动位置错误** | 中 | 用户切回生成中的线程时，列表停留在顶部附近，无法自动跟随最新输出，需要手动滚动到底部 |
| **模型选择器回退** | 高 | 用户切回对话后选择器显示旧模型；下一次发送会在用户未察觉的情况下静默使用旧模型，可能产生不符合预期的模型行为或成本 |
| **缓存状态污染** | 中 | 切换离开时 SWR 缓存可能写入旧模型快照，导致后续返回时错误恢复旧模型 |
| **用户操作误导** | 中 | 模型展示与实际生成模型不一致，削弱用户对当前会话配置的信任 |

## 经验教训

### 1. UI 中与线程相关的状态必须按线程隔离或显式重置

`pinDisengagedRef` 这类组件生命周期 ref 不会因为业务实体变化而自动重置。线程切换时，组件重用的状态必须通过 `scrollKey` 等业务键显式复位，否则会跨线程污染行为。

**行动项**: 审查所有聊天/线程相关组件的 ref 和 `useState`，列出需要在 `threadId` 或 `scrollKey` 变化时重置的状态，并补充回归测试。

### 2. 服务端状态转换与业务字段应在同一写入中完成

模型选择是本次生成请求的上下文一部分，应在标记 `isGenerating` 的状态转换时一并持久化，而不是在深层异步流程中后补。否则任何在该窗口期发生的缓存读取/写入都可能让旧值复活。

**行动项**: 检查所有 `updateThread` 等状态转换，确保事务逻辑上的关联字段在同一个数据库写入中更新；尤其是会触发客户端广播的状态变更。

### 3. 客户端缓存同步必须完整处理事件负载，缺少事件处理会导致陈旧状态回灌

广播 `thread_generating` 之前只同步了 `isGenerating`，完全忽略 `model`。当客户端需要把本地状态写回缓存时，陈旧的 `model` 就会覆盖服务端已选择的新值。所有事件消费者必须对新增字段保持向后兼容但及时同步。

**行动项**: 为 `thread_generating`、`thread_updated` 等广播事件建立负载 schema 和统一同步组件，避免多个消费者各自处理导致状态漂移。

## 预防措施

### 短期

- [ ] 为“切出并切回生成中的线程”添加 E2E 测试，覆盖滚动位置和模型选择器状态。
- [ ] 审查 `VirtualizedMessageList` 中所有组件级 ref/state 的线程隔离行为。
- [ ] 补齐 `thread_generating` 事件的负载类型定义（含 `model`、`ephemeralModel`），并更新所有消费者。
- [ ] 在 Discord #bug-report 中回复 Hileb 验证修复。

### 长期

- [ ] 将“生成开始”的线程状态变更设计为原子事件：在数据库写入时同时包含 `isGenerating` 和 `model`，并通过统一广播负载同步给客户端。
- [ ] 抽象线程切换生命周期的状态重置策略，避免依赖组件重挂载或手写副作用来恢复默认状态。
- [ ] 对 SWR 缓存写入建立来源校验，避免从旧快照回灌服务端已更新的标量字段。

## 相关文档

- `src/components/VirtualizedMessageList.tsx` — 虚拟列表滚动、pin 状态、单消息挂载与历史批量加载路径
- `electron/server.ts` — 服务端生成入口、线程状态转换与 `thread_generating` 广播
- `src/components/ChatLayout.tsx` — 当前线程模型元数据同步
- `src/components/ThreadGenerationCacheSync.tsx` — SWR 缓存在生成状态及模型变化时的一致性修补