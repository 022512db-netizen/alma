# Postmortem: 聊天生成中止导致的线程状态与持久化异常

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-121 |
| **严重级别** | P1 - 高优先级（核心聊天流程异常，导致消息显示与持久化状态不一致） |
| **影响范围** | 所有在聊天生成过程中执行“停止生成”或在生成结束时停留在当前线程的用户；涉及消息流式展示、工具调用状态持久化、线程切换后消息恢复显示 |
| **发生时间** | 2026-05-06 |
| **持续时间** | 约 17 秒 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故涉及聊天生成流程中的两个相互独立但都与“状态同步”相关的问题，分别发生在后端持久化路径与前端线程缓存同步路径。

第一类问题出现在**用户主动中止生成**时。虽然 `stopGeneration()` 会立即将正在执行中的工具调用状态从 `input-streaming` / `input-available` 修正为 `output-error`，并通过广播让当前 UI 正确显示“已中止/出错”，但流式处理循环尾部仍会无条件执行一个**延迟的数据库写入闭包** `pendingStreamingDbWrite()`。该闭包捕获的是中止前最后一次流式快照，其中工具状态仍然是“pending”。结果是：前端当下看起来已经修复，但数据库又被旧快照回写覆盖，用户切换线程再切回来后，重新从数据库加载消息时，会看到工具重新变成 pending，并带有加载动画，形成“UI 与持久化状态不一致”的异常。

第二类问题出现在**生成完成**时。前端 `ChatLayout.tsx` 中为了保持 SWR 缓存里各线程的 `isGenerating` 状态同步，会在收到 `thread_generating` 广播后对缓存执行 `mutate`。但对于“当前正在查看的线程”，其消息内容是由 WebSocket 流式事件直接写入 React 本地状态 `currentThread` 的，**并不会同步写回 SWR cache**。因此，SWR cache 中当前线程的 `messages` 往往仍然是旧快照。此时如果对当前线程执行一次只修改 `isGenerating` 的 `mutate`，会产生一个新的 `swrThread` 引用，触发上层同步逻辑，将这个“消息陈旧但 isGenerating 更新过”的缓存对象回灌到 `currentThread`，从而把刚刚流式渲染出来的用户消息和助手回复覆盖掉。用户表现为：生成一结束，刚出现的消息突然消失；切换到别的线程再切回来，由于重新从数据库拉取，消息又会“恢复”。

这两个问题共同指向一个更深层的根因：**系统在多个数据源之间（流式内存状态、延迟写库闭包、SWR cache、本地 React 状态）缺少明确的一致性边界与所有权划分**。结果是“后到达的旧状态”覆盖了“先到达但更正确的新状态”，造成用户可见的状态回退。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-06 18:16:00 +0800 | 修复当前线程收到 `thread_generating` 事件时，SWR cache 反向覆盖本地流式消息，导致消息消失 | `3aee314d` |
| 2026-05-06 18:16:17 +0800 | 修复生成中止后仍执行延迟 DB flush，导致工具状态被旧快照回写为 pending | `823d309a` |

## 根因分析

### 问题 1: 生成中止后，延迟的流式数据库写入覆盖了已修正的最终状态

**文件**: `electron/server.ts`

**问题**：  
后端流式生成逻辑中存在一个节流/延迟写库机制，通过 `pendingStreamingDbWrite` 在循环尾部统一 flush 流式消息状态。这个设计本身用于减少数据库写入频率，但在“停止生成”场景下引入了竞争条件：

1. `stopGeneration()` 先读取数据库中的消息行，并将工具部件从 `input-streaming` / `input-available` 修正为 `output-error`，然后广播 `message_updated`，因此当前 UI 立即显示正确。
2. 流式 `for-await` 循环在下一次 abort 检查时退出，但退出后尾部仍无条件执行 `pendingStreamingDbWrite()`。
3. 这个闭包保存的是**中止前最后一次流式快照**，其中工具仍处于 pending 状态。
4. 于是旧快照写回数据库，覆盖了 `stopGeneration()` 已经落盘的最终状态。
5. 用户一旦切换线程再回来，前端从数据库重建消息，就会看到工具重新显示为 pending，造成状态回退。

这不是简单的“少了一个 abort 判断”，而是一个典型的**过期写入（stale write）覆盖最终状态**问题：系统没有在最终 flush 时识别“当前待写快照是否仍然有效”。

```typescript
// 问题代码
if (streamingDbWriteTimer) {
    clearTimeout(streamingDbWriteTimer);
    streamingDbWriteTimer = null;
}
if (pendingStreamingDbWrite) {
    pendingStreamingDbWrite();
    pendingStreamingDbWrite = null;
}
```

**修复**：  
修复方案是在执行延迟 flush 前检查 `abortController.signal.aborted`。如果当前生成已经被中止，则**直接丢弃** `pendingStreamingDbWrite`，因为 `stopGeneration()` 已经负责写入更正确的最终状态。也就是说，系统明确规定：**中止后的最终状态以 stopGeneration 写入为准，任何中止前捕获的流式快照都视为过期，不得再落盘。**

```typescript
// 修复代码
if (streamingDbWriteTimer) {
    clearTimeout(streamingDbWriteTimer);
    streamingDbWriteTimer = null;
}
if (pendingStreamingDbWrite) {
    if (!abortController.signal.aborted) {
        pendingStreamingDbWrite();
    }
    pendingStreamingDbWrite = null;
}
```

**根因本质**：
- 延迟写入闭包持有的是**历史状态快照**，却在“最终状态已被其他路径提交”后仍被允许执行
- 终态写入与流式快照写入之间没有版本约束、状态机约束或 abort 语义约束
- 系统默认“循环结束后的 flush 一定是正确的”，但在 abort 分支上该假设不成立

---

### 问题 2: 当前线程的 `thread_generating` 缓存更新覆盖了流式消息状态

**文件**: `src/components/ChatLayout.tsx`

**问题**：  
前端为修复“离屏线程生成结束后重新切回，仍然保留 `isGenerating=true`”的问题，引入了对 `thread_generating` 事件的 SWR cache 同步逻辑。这个逻辑对于**非当前线程**是合理的，因为这些线程没有活跃的本地流式状态，只能依赖缓存快照。

但对**当前正在浏览的线程**来说，消息内容由 WebSocket 事件（如 `message_added`、`message_delta`、`message_updated`）直接更新 React 本地状态 `currentThread`，而不是 SWR cache。因此：

- `currentThread.messages` 是最新的流式内容
- `swrThread.messages` 仍是最早 fetch 时的旧快照，可能甚至不包含刚发出的用户消息或刚生成的助手回复

当 `thread_generating { isGenerating: false }` 到达时，旧逻辑会无差别执行：

1. `mutate('thread-${id}', current => ({ ...current, isGenerating }))`
2. 生成新的 `swrThread` 引用
3. 触发上层依赖 `swrThread` 的同步 effect
4. `setCurrentThread(swrThread)` 将旧消息快照覆盖当前线程本地状态

结果就是：生成结束时，刚渲染出来的消息突然消失。线程切换后重新拉取数据库，又看起来“恢复正常”，使问题更具迷惑性。

```typescript
// 问题代码
if (message.type === 'thread_generating') {
    const threadData = message.data as { id: string; isGenerating: boolean; model?: string };
    if (!threadData?.id) return;
    mutate(
        `thread-${threadData.id}`,
        (current: ChatThreadWithMessages | undefined) => {
            if (!current) return current;
            if (current.isGenerating === threadData.isGenerating) return current;
            return { ...current, isGenerating: threadData.isGenerating };
        },
        { revalidate: false }
    );
}
```

**修复**：  
修复策略是将这类 cache mutation 限定为**仅针对离屏线程**。对于当前线程，不再更新 SWR cache 的 `isGenerating`，而是依赖 `Chat.tsx` 自身的 `thread_generating` 处理逻辑维护 `localIsLoading`。这样可以避免让“陈旧缓存对象”重新进入 `currentThread` 同步链路。

```typescript
// 修复代码
if (message.type === 'thread_generating') {
    const threadData = message.data as { id: string; isGenerating: boolean; model?: string };
    if (threadData?.id && threadData.id !== threadId) {
        mutate(
            `thread-${threadData.id}`,
            (current: ChatThreadWithMessages | undefined) => {
                if (!current) return current;
                if (current.isGenerating === threadData.isGenerating) return current;
                return { ...current, isGenerating: threadData.isGenerating };
            },
            { revalidate: false }
        );
    }
    // Fall through — don't return, so other downstream handlers (none today,
    // but future-proof) still see the event.
}
```

**根因本质**：
- 同一线程的数据同时存在于两个来源：`currentThread`（本地流式状态）和 `swrThread`（缓存快照）
- 代码只更新了缓存中的元信息 `isGenerating`，但没有同步消息内容，导致对象内部字段新旧混杂
- 随后又通过引用变化触发状态回写，形成“**局部更新触发全量回灌**”问题
- 缺少“当前线程由谁负责、离屏线程由谁负责”的明确所有权划分

---

### 问题 3: 多状态源架构中缺少“唯一事实来源（Single Source of Truth）”

**涉及文件**: `electron/server.ts`, `src/components/ChatLayout.tsx`

**问题**：  
本次事故虽然表现为两个 bug，但本质上都源自同一类架构缺陷：系统同时维护了多份聊天状态副本，每份副本面向不同职责，但缺乏清晰边界。

具体包括：

- 后端内存中的流式 `uiMessage`
- 延迟执行的 `pendingStreamingDbWrite` 闭包
- 数据库中的消息最终状态
- 前端 React 本地状态 `currentThread`
- SWR cache 中的 `swrThread`

在这种结构下，如果没有额外机制保证“谁是最终权威、谁只能派生、谁不能回写”，就很容易出现以下问题：

1. **旧快照晚于新状态落盘**，造成数据库回退
2. **缓存元信息更新触发对象整体替换**，造成本地流式状态被覆盖
3. **用户操作（停止生成、线程切换）暴露状态同步窗口**，使隐藏 bug 变成可见异常

这意味着问题并不只是在具体判断条件上，而是在于：
- 流式消息状态没有统一的生命周期约束
- 前端缓存和本地状态的同步方向不是单向的
- 延迟写入缺少“过期失效”机制

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `823d309a` | fix(chat): drop pending streaming DB flush when generation is aborted |
| `3aee314d` | fix(chat): stop thread_generating cache mutation from clobbering current thread |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **工具状态回退** | 高 | 用户点击“停止生成”后，当前界面显示工具已中止/报错，但切换线程再返回后，工具重新显示为 pending，并带有加载动画 |
| **消息可见性异常** | 高 | 生成完成时，刚发送的用户消息和刚生成的助手回复可能瞬间消失 |
| **线程状态不一致** | 中 | 当前线程、离屏线程、数据库持久化状态之间可能短暂不一致 |
| **交互可信度下降** | 中 | 用户看到“消息消失后又恢复”“停止后又回到加载中”，会怀疑生成结果是否真实保存 |
| **线程切换后恢复** | 低 | 多数情况下切换线程并重新加载后可恢复显示，但这种“恢复”掩盖了底层状态同步缺陷 |

## 经验教训

### 1. 延迟写入必须具备“过期快照失效”机制

任何基于闭包保存快照并异步落盘的机制，都必须考虑该快照在执行时是否仍然有效。尤其在中止、回滚、终态修正等场景下，旧快照通常不应再写入数据库。

**行动项**: 为所有节流/防抖型持久化逻辑增加“状态代际”或“abort-aware”校验，防止过期写入覆盖终态。

### 2. 当前活跃视图与离屏缓存必须明确职责边界

当前线程通常由流式事件驱动，离屏线程通常由缓存快照驱动。这两类状态不能使用同一套无差别更新逻辑，否则就会出现“缓存修一个字段，却覆盖整个对象”的问题。

**行动项**: 建立前端状态管理规范，明确“当前线程使用本地状态、离屏线程使用缓存状态”的单向同步原则。

### 3. 局部字段更新不应隐式触发全量对象回灌

表面上只是在 SWR cache 中修改 `isGenerating`，实际却通过对象引用变化触发了 `setCurrentThread(swrThread)`，导致完整消息列表被旧数据覆盖。这说明在响应式系统里，局部变更的副作用可能远大于预期。

**行动项**: 对所有 `mutate`、`setState`、`effect` 链路进行依赖审查，识别“局部更新引发全量替换”的风险点。

### 4. “切换线程可恢复”不是修复，而是掩盖问题

本次两个问题都具有一个共同特征：用户切换线程后看起来“恢复正常”。这容易让问题在测试和日常使用中被误判为偶发 UI 抖动，但实际上底层已经存在一致性破坏。

**行动项**: 测试用例中增加“不切线程观察最终状态”和“切线程后重建状态”的双路径断言，防止刷新/切换掩盖真实缺陷。

## 预防措施

### 短期
- [ ] 为“停止生成”场景添加集成测试：验证工具状态在 UI、广播事件、数据库重载后三者一致
- [ ] 为 `thread_generating` 事件添加前端回归测试：验证当前线程生成结束时消息不会消失
- [ ] 审计所有 `pending*Write` / deferred flush 逻辑，检查是否存在 abort 后仍执行的过期写入
- [ ] 审计所有 SWR `mutate` 调用，检查是否会影响当前活跃线程的本地流式状态

### 长期
- [ ] 重构聊天状态架构，明确数据库、流式内存状态、SWR cache、React 本地状态之间的单向数据流
- [ ] 为消息状态更新引入版本号或 monotonic revision，防止旧快照覆盖新状态
- [ ] 将“当前线程”和“离屏线程”拆分为不同的数据同步策略，避免共享同一套缓存更新逻辑
- [ ] 建立生成生命周期状态机（streaming / aborting / aborted / finalized），使持久化与前端展示基于显式状态转换而非隐式时序

## 相关文档

- `electron/server.ts` - 后端聊天生成流式处理与数据库持久化逻辑
- `src/components/ChatLayout.tsx` - 前端线程布局、SWR cache 同步与线程广播事件处理逻辑