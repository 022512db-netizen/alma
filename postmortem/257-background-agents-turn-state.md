# Postmortem: 后台代理运行时的对话轮次状态修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-257 |
| **严重级别** | P1 - 高 (用户可见状态错误 / 实时数据丢失) |
| **影响范围** | 所有使用 Task 工具启动 `run_in_background` 后台代理的用户 |
| **发生时间** | 2026-09-19 04:12 ~ 05:04（修复时间跨度；缺陷实际存在时间可能更长） |
| **持续时间** | 约 52 分钟（两次修复提交时间跨度） |
| **修复 Commits** | 2 个 |

## 事故描述

当主代理（父轮次）通过 Task 工具以 `run_in_background` 方式派发后台子代理后，父轮次可以正常结束，但后台子代理会继续运行。此时系统在多个层面仍将后台代理的状态与父轮次生命周期绑定，导致以下问题：

1. **完成状态误报**：父轮次已经结束，但后台代理仍在运行。UI 的 footer 仍显示 "Worked for …"（已完成），与仍在 Streaming 的子代理卡片状态矛盾。
2. **空闲重同步误判**：后台子代理的 Bash 输出被广播为线程级 `message_delta`，Chat.tsx 中的空闲重同步逻辑将其误判为父轮次仍在运行的证据，把已经完成的回复重新标记为 Streaming，导致 footer 和悬浮工具栏消失。
3. **实时流丢失**：后台子代理在父轮次结束后发起的 Bash 调用，由于其所依赖的线程级 Bash 流上下文已被清理，得不到任何流式输出。
4. **实时快照/持久化损坏**：父轮次结束时清理子代理累加器，后台代理仍在运行时累加器被清除，下一个 delta 从空 parts 重建，导致 live snapshot 接口返回 stub，节流的 DB 写入将 stub 覆盖真实行。
5. **晚加入/刷新状态错误**：重新加载或后加入的渲染端从持久化 rows 加载，后端行被误标为已完成，导致 footer 显示 "Worked for" 而代理实际仍在运行。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-19 04:12:14 | 第一次修复：轮次结束后仍有后台代理运行时，不再显示“已完成”状态 | `364ebf96` |
| 2026-09-19 05:04:43 | 第二次修复：后台代理在轮次结束后保留实时转录，Bash 输出走独立子代理路由 | `89a10459` |

## 根因分析

### 核心问题：后台子代理的生命周期与父轮次生命周期耦合

后台子代理（`run_in_background`）会在派发它的父轮次结束之后继续运行。然而服务端和渲染端的多个模块仍然把子代理的实时状态、Bash 流、累加器等资源绑定在父轮次的生命周期上。当父轮次结束时，这些资源被清理或误用，导致状态污染、实时输出丢失和持久化损坏。

### 问题 1: 提示词与模型行为未约束后台代理的轮次生命周期

**文件**: `electron/server.ts`, `electron/tools/task.ts`

**问题**：模型可以在派发后台代理后立即结束回复，而提示词和 Task 工具的返回消息没有明确禁止这种行为。用户看到的是一个“已完成”的回复，但下面还挂着未完成的子代理卡片。

**修复**：在系统提示词和 Task 工具说明中明确"委派不结束轮次"的规则，并加强后台分支返回消息的提示。

系统提示词新增内容：
```text
DELEGATION STAYS IN THE TURN — Delegating to a Task/subagent does not finish your job;
the turn is not done until the delegated work is done. Run subagents in the foreground
(several Task calls in one message run in parallel, and the turn waits for all of them).
Use run_in_background only when the user explicitly asked for it or you have independent
work to do meanwhile; if you have nothing else to do, wait with TaskOutput (block: true)
instead of ending your reply with "the agents are running". Ending the turn while your
subagents are still working shows the user a finished reply with unfinished work under it.
```

Task 工具说明修改：

```typescript
// 修复前
- For user-facing specialist work, prefer foreground execution so the user can watch the agent's progress stream inline. Use run_in_background only when concurrency matters more than live visibility, or when the user explicitly wants background work.
- Launch multiple agents concurrently whenever possible, to maximize performance; to do that, use a single message with multiple tool uses

// 修复后
- For user-facing specialist work, prefer foreground execution so the user can watch the agent's progress stream inline. Foreground is NOT sequential: several foreground Task calls in one message run concurrently and your turn waits for all of them.
- Launch multiple agents concurrently whenever possible, to maximize performance; to do that, use a single message with multiple tool uses (foreground). Parallelism alone is never a reason to use run_in_background.
```

后台代理启动返回消息修改：

```typescript
// 修复前
message: started ? 'Agent started in background. Use TaskOutput to check results.' : 'Failed to start background agent.',

// 修复后
message: started
    ? 'Agent started in background. If you have nothing else to do meanwhile, wait for it with TaskOutput (block: true) instead of ending your turn; the conversation resumes automatically when it finishes.'
    : 'Failed to start background agent.',
```

### 问题 2: Footer 完成判定未考虑仍在运行的后台子代理

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：消息卡片的 footer 完成判定 `workedForLabel` 只判断了 `isUser || messageIsStreaming`，当父轮次已经结束（`messageIsStreaming === false`）但其派生的后台子代理仍在流式传输时，仍然显示 "Worked for …"，与子代理卡片的 Streaming 状态冲突。

**修复**：新增 `runningBackgroundAgents` 计数，当该消息自己的子代理仍在流式传输时，footer 显示"后台代理运行中"而不是"已完成"。

```typescript
// 修复前
const workedForLabel = (() => {
    if (isUser || messageIsStreaming) return null;
    const parts = message.message.parts;
    if (!Array.isArray(parts) || !parts.some(p => isToolUIPart(p) || isDynamicToolPart(p))) return null;
    // ...
})();

// 修复后
const runningBackgroundAgents = (() => {
    if (isUser || messageIsStreaming || !subagentMessages) return 0;
    let count = 0;
    for (const subagent of subagentMessages.values()) {
        if (subagent.isStreaming) count++;
    }
    return count;
})();

const workedForLabel = (() => {
    if (isUser || messageIsStreaming || runningBackgroundAgents > 0) return null;
    // ...
})();
```

渲染部分：

```tsx
// 修复前
{workedForLabel && (
    <span className="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
        <Activity className="size-3.5" />
        Worked for {workedForLabel}
    </span>
)}

// 修复后
{runningBackgroundAgents > 0 ? (
    <span className="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground" data-testid="background-agents-running">
        <Loader2 className="size-3.5 animate-spin" />
        {t('chat.backgroundAgentsRunning', { count: runningBackgroundAgents })}
    </span>
) : (
    workedForLabel && (
        <span className="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
            <Activity className="size-3.5" />
            {t('chat.workedFor', { duration: workedForLabel })}
        </span>
    )
)}
```

### 问题 3: 渲染端空闲重同步将子代理 Bash 增量误判为父轮次活动

**文件**: `src/pages/Chat.tsx`

**问题**：Chat.tsx 的 idle-resync heal 逻辑在收到任意线程 `message_delta` 时，会认为父轮次仍在运行并将 `isLoading` 设为 `true`。后台子代理的 Bash 输出之前以 `subagent-<taskId>-<ts>` 作为 `messageId` 广播为线程级 `message_delta`，这被该逻辑误判为父轮次活动，导致已完成的回复被重新标记为 Streaming。

**修复**：在空闲重同步中排除子代理消息 ID。通过 `parseTaskIdFromSubagentMessageId` 判断消息是否属于子代理，如果是则直接返回，不触发 heal。

```typescript
// 修复前
const deltaData = message.data as { threadId?: string };
if (deltaData.threadId !== threadId) return;
if (!localIsLoadingRef.current) {
    console.warn('[Chat] delta arrived for a thread we thought was idle — resyncing loading state');
    handleIsLoadingChange(true);
}

// 修复后
const deltaData = message.data as { threadId?: string; messageId?: string };
if (deltaData.threadId !== threadId) return;
if (parseTaskIdFromSubagentMessageId(deltaData.messageId)) return;
if (!localIsLoadingRef.current) {
    console.warn('[Chat] delta arrived for a thread we thought was idle — resyncing loading state');
    handleIsLoadingChange(true);
}
```

### 问题 4: 后台代理的 Bash 输出流与父轮次上下文绑定，轮次结束后丢失流并错误广播为线程增量

**文件**: `electron/server.ts`, `electron/tools/bashStreamingContext.ts`

**问题**：子代理的 Bash 输出通过父代生成周期的 `BashStreamingContext` 广播，地址是 `subagent-…` id 的线程级 `message_delta`。该上下文在父轮次结束时被清除，导致后台代理在轮次结束后发起的 Bash 调用没有任何流式输出。同时，错误地以线程 `message_delta` 广播子代理输出，导致渲染端空闲重同步误判。

**修复**：引入 `setSubagentBashStreamingContext`，将子代理的 Bash 流通过独立路由发送，并以 `subagent_message_delta` 事件投递到子代理卡片，不再作为线程 `message_delta` 广播。

构造器中注册子代理 Bash 流上下文：
```typescript
// 新增
let subagentBashSeq = 0;
setSubagentBashStreamingContext({
    broadcastBashStream: (subagentMessageId, toolCallId, partIndex, chunk) => {
        const acc = this.subagentAccumulators.get(subagentMessageId);
        if (!acc) return;
        this.broadcastSubagentBashDelta(subagentMessageId, {
            type: 'tool_output_streaming',
            messageId: subagentMessageId,
            threadId: acc.threadId,
            seq: ++subagentBashSeq,
            partIndex,
            toolCallId,
            stream: chunk,
        });
    },
    broadcastBashPartUpdate: (subagentMessageId, toolCallId, partIndex, updates) => {
        const acc = this.subagentAccumulators.get(subagentMessageId);
        if (!acc) return;
        this.broadcastSubagentBashDelta(subagentMessageId, {
            type: 'part_update',
            messageId: subagentMessageId,
            threadId: acc.threadId,
            seq: ++subagentBashSeq,
            partIndex,
            toolCallId,
            updates,
        });
    },
});
```

父轮次 Bash 广播改为统一路由：
```typescript
// 修复前（两处 broadcastBashStream / broadcastBashPartUpdate 中直接调用）
this.broadcastThreadSync('message_delta', {
    messageId: targetMessageId,
    threadId,
    deltas: [delta],
});

// 修复后
const broadcastBashDelta = (targetMessageId: string, delta: MessageDelta) => {
    if (this.parseTaskIdFromSubagentMessageId(targetMessageId)) {
        this.broadcastSubagentBashDelta(targetMessageId, delta);
        return;
    }
    this.broadcastThreadSync('message_delta', {
        messageId: targetMessageId,
        threadId,
        deltas: [delta],
    });
};
```

新增的子代理 Bash 增量投递方法：
```typescript
private broadcastSubagentBashDelta(subagentMessageId: string, delta: MessageDelta): void {
    const acc = this.subagentAccumulators.get(subagentMessageId);
    if (!acc) return;
    this.broadcastThreadSync('subagent_message_delta', {
        context: {
            taskId: acc.taskId,
            threadId: acc.threadId,
            parentMessageId: acc.parentMessageId,
            parentToolCallId: acc.parentToolCallId,
            subagentMessageId,
        },
        deltas: [delta],
    });
}
```

### 问题 5: 轮次结束时清理子代理累加器会清掉仍在运行的后台代理实时转录

**文件**: `electron/server.ts`

**问题**：`purgeSubagentAccumulators` 在父轮次生成结束时，无差别地删除该线程的所有子代理累加器。对于仍在运行的后台代理，累加器被删除后，下一个 delta 会从空 parts 重建实时转录，导致 live snapshot 接口返回 stub，节流的 DB 写入将 stub 覆盖真实行，直到后台代理完成。

**修复**：清理前检查任务状态，跳过仍在运行的后台代理。

```typescript
// 修复前
private purgeSubagentAccumulators(threadId: string): void {
    for (const [key, acc] of this.subagentAccumulators) {
        if (acc.threadId === threadId) {
            this.subagentAccumulators.delete(key);
        }
    }
}

// 修复后
private purgeSubagentAccumulators(threadId: string): void {
    for (const [key, acc] of this.subagentAccumulators) {
        if (acc.threadId !== threadId) continue;
        const task = getTaskRecord(acc.taskId);
        if (task?.runInBackground && task.status === 'running') continue;
        this.subagentAccumulators.delete(key);
    }
}
```

### 问题 6: 晚加入或刷新后无法获取后台代理实时状态

**文件**: `src/components/ChatLayout.tsx`, `src/lib/deltaAccumulator.ts`, `src/lib/subagentAccumulator.ts`

**问题**：重新加载或晚加入的渲染端从持久化 rows 加载消息，而持久化 rows 由于问题 5 可能被 stub 覆盖，或者本身已经标记为 finished。渲染端无法得知后台代理仍在运行，导致 footer 显示 "Worked for"。

**修复**：`ChatLayout` 在进入线程时，通过 `seedLive` 从 live snapshots（`getLiveSubagentSnapshots`）填充渲染端累加器。这样晚加入者可以看到真实的 footer 状态、实时增量以及完成翻转。渲染端累加器还支持按 `toolCallId` 应用 Bash 来源的增量（`tool_output_streaming` 和 `part_update`），与转录序列号无关。

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始架构设计 | 子代理 Bash 流、累加器等资源绑定线程/父轮次生命周期 |
| 初始提示词设计 | 未明确禁止模型在派发后台代理后结束轮次 |
| UI 完成判定 | Footer 只检查父消息流式状态，未聚合子代理状态 |
| 空闲重同步逻辑 | 未对 `message_delta` 的来源消息 ID 进行身份校验 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `364ebf96` | fix(chat): a turn with agents still running in the background is not "done" |
| `89a10459` | fix(chat): background agents keep their live transcript after the turn ends |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **状态误报** | 高 | 父轮次已结束但后台代理仍在运行时，UI 显示 "Worked for" 已完成状态 |
| **UI 状态污染** | 高 | 已完成的回复被空闲重同步误判为 Streaming，footer 和悬浮工具栏消失 |
| **实时数据丢失** | 高 | 后台代理在父轮次结束后发起的 Bash 调用无流式输出 |
| **持久化损坏** | 高 | 累加器 stub 可能覆盖真实的子代理转录行 |
| **晚加入体验差** | 中 | 刷新或后加入用户看到错误的完成状态，不知道代理仍在运行 |
| **模型行为误导** | 中 | 模型可能派发后台代理后立即结束回复，留下未完成工作 |

## 经验教训

### 1. 后台任务的上下文必须与派发它的请求生命周期解耦

后台子代理在父轮次结束后继续运行，但 Bash 流上下文、累加器等资源却绑定在父轮次的生命周期上，一旦父轮次结束就被清理或误用。后台任务应当拥有独立的上下文和生命周期管理，不依赖父请求的存在。

**行动项**: 审查所有与线程/轮次生命周期绑定的资源，识别哪些仍可能被后台任务使用，并为其建立独立上下文（如 `AsyncLocalStorage`、独立路由标识等）。

### 2. 空闲重同步等启发式逻辑必须对事件来源进行身份校验

Chat.tsx 的 idle-resync heal 将任意线程 `message_delta` 视为父轮次活跃的证据，没有校验 `messageId` 是否确实属于父消息。子代理的 `subagent-…` 消息 ID 混入线程增量后直接触发了误判。对事件来源进行身份校验是避免跨对象状态污染的基本要求。

**行动项**: 对所有基于事件推断状态的逻辑进行审查，确保事件来源对象身份校验到位，尤其是来自子代理/后台任务的增量。

### 3. 完成状态的 UI 判定必须聚合所有相关工作状态

Footer 的 "Worked for" 只考虑了父消息本身的流式状态，忽略了其派生的子代理是否仍在运行。用户看到的“完成”必须是整个工作单元（包括其所有子任务）完成后的状态，而不是局部状态。

**行动项**: 建立统一的任务/子任务状态聚合机制，UI 的完成指示、持久化状态、实时快照都应基于完整的工作单元状态。

### 4. 资源清理必须基于运行时状态，不能只按生命周期边界

`purgeSubagentAccumulators` 在生成结束时无差别清理整个线程的子代理累加器，没有检查后台任务是否仍在运行。清理逻辑必须感知运行时状态，避免清除活跃任务的关键实时数据。

**行动项**: 对所有清理/回收函数增加运行时状态检查，确保不会清除仍在使用的资源。

## 预防措施

### 短期

- [ ] 添加后台代理在父轮次结束后继续 Bash 输出的集成测试，覆盖 `subagent_message_delta` 路由
- [ ] 审查所有 `message_delta` / `subagent_message_delta` 处理逻辑，确保来源消息 ID 校验
- [ ] 添加后台代理 Footer 状态切换的 E2E 测试，覆盖晚加入/刷新场景
- [ ] 审查 `purgeSubagentAccumulators` 等清理函数是否能正确感知后台任务运行状态
- [ ] 添加提示词回归测试，确保"委派不结束轮次"等关键约束不被后续修改破坏

### 长期

- [ ] 将子代理实时流、累加器、消息传递等全部迁移到独立的子代理生命周期管理，不再借用父轮次上下文
- [ ] 定义标准的子代理事件契约（如 `subagent_message_delta`、`subagent_completed`），渲染端按契约处理，消除启发式推断
- [ ] 建立后台任务状态机，UI、服务端、持久化统一基于状态机判断
- [ ] 引入自动化测试覆盖 `run_in_background` 全生命周期，包括父轮次结束、刷新、晚加入、Bash 流式输出、完成翻转等关键路径

## 相关文档

- `electron/server.ts` - 服务端父轮次 Bash 路由、子代理独立路由、`purgeSubagentAccumulators` 修改、系统提示词新增
- `electron/tools/bashStreamingContext.ts` - Bash 流上下文管理，新增子代理独立 Bash 流上下文
- `electron/tools/bashStreamingContext.test.ts` - 子代理 Bash 路由单元测试
- `electron/tools/task.ts` - Task 工具使用说明与后台启动返回消息修改
- `src/pages/Chat.tsx` - 空闲重同步逻辑修复，排除子代理消息 ID
- `src/components/ChatMessageCard.tsx` - Footer 状态显示逻辑，新增后台代理运行中指示
- `src/components/ChatLayout.tsx` - 线程进入时从 live snapshot 填充渲染端累加器
- `src/components/ai-elements/task-tool.tsx` - 子代理 Bash 详情滚动输出渲染
- `src/lib/deltaAccumulator.ts` - 渲染端 delta 累加器，支持 Bash 来源增量带外应用
- `src/lib/subagentAccumulator.ts` - 子代理累加器，支持 live snapshot seed
- `src/lib/subagentAccumulator.test.ts` - 子代理累加器测试
- `src/lib/subagentMessageUtils.ts` - 子代理消息 ID 解析工具，用于来源身份校验