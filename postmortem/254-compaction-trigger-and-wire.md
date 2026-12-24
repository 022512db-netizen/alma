# Postmortem: 上下文压缩触发与线协议修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-254 |
| **严重级别** | P1 - 高 (核心功能失效 / 上下文正确性问题) |
| **影响范围** | 所有使用上下文压缩功能的长线程用户，尤其是使用 Task 子代理、Claude CLI 模型以及手动压缩的用户 |
| **发生时间** | 2026-09-18 02:15 ~ 2026-09-18 03:18 |
| **持续时间** | 约 1 小时 3 分钟（修复窗口） |
| **修复 Commits** | 2 个 |

## 事故描述

上下文压缩系统在多个触发路径上存在严重缺陷，导致线协议（wire protocol）中摘要消息的放置位置错误、压缩触发阈值失真以及子代理上下文溢出。具体表现为：

1. **摘要消息在线协议中位置错误**：指示行（indicator row）被持久化在线程末尾，但构建有效消息时摘要被放置在指示行所在位置，即保留尾部的**之后**。模型读取到的上下文顺序变成"先看正文，最后才看之前的对话摘要"，导致理解错乱，且下一次压缩无法识别该摘要为前导摘要进行合并。

2. **手动压缩在含摘要线程上失效**：当线程已存在前导摘要载体时，手动压缩的 `findWithinTurnPartSplit` 无法识别该摘要为合法回合起点，导致压缩操作直接返回 null，用户点击压缩按钮无效。

3. **Claude CLI 模型用量会计错误**：`claude-cli-model` 在 `result` 事件中使用了**整个运行累计的 usage 总和**（多次 API 调用的总和）作为最终 usage，而上下文仪表盘和压缩触发器需要的是**最后一次请求**的用量。这会把 32k 的上下文误报为 94k，导致本不该压缩的线程被触发压缩。

4. **子代理循环从不压缩**：Task 工具委派读取大量文档时，子代理自身上下文可能超过模型窗口限制。由于缺少子代理压缩模块，父线程的压缩触发算术没有接入通用 `streamText prepareStep`，导致子代理请求在真实 64k 窗口下输入达到 66,360 tokens 仍未被压缩。

5. **触发阈值使用字符启发式，高估约 30%**：预请求检查使用纯字符数估算 token，对重复性散文过度计数，导致一个实际 45.8k / 71.5% 的线程被估算为 "81.2%"，触发不必要的压缩，损失上下文本该保留的内容。

6. **摘要生成器存储内部草稿**：摘要模型的输出中保留了 `<analysis>` 内部推理块，且输入提示词可能超出模型输出上限。修复时需要剥离分析块、限制提示词长度并在输出截断时重试。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-18 02:15 | 修复 mid-turn、turn-end 与手动压缩一致性问题，使摘要放置和线协议对齐 | `7402016c` |
| 2026-09-18 03:18 | 修复压缩触发基于实测用量，并新增子代理循环压缩 | `69a81802` |

## 根因分析

### 问题 1：摘要位置与线协议不一致

**文件**: `electron/compaction-view.ts`

**问题**：`buildEffectiveMessages` 在处理压缩指示行时，将摘要消息直接 `push` 到消息列表末尾。但指示行是压缩发生时线程状态的快照，其存储位置在线程末尾，而摘要实际应该替代的是**被压缩掉的行**。这导致摘要出现在保留尾部的后面，模型读取线协议时顺序颠倒；同时下一次压缩无法将其识别为前导摘要，导致重复存储或错误合并。

```typescript
// 问题代码
export function buildEffectiveMessages(rows: CompactionViewRow[]): UIMessage[] {
    const messages: UIMessage[] = [];

    for (const row of rows) {
        if (row.metadata?.isCompacted) continue;

        const compactedPartsBefore = partialCompactionOffset(row);
        // ...
        pushRow(messages, row, { ...row.message, parts });
    }
    return messages;
}

function pushRow(messages: UIMessage[], row: CompactionViewRow, message: UIMessage): void {
    if (row.metadata?.isCompactionIndicator) {
        const summary = row.metadata?.compactionSummary;
        if (typeof summary === 'string' && summary.trim().length > 0) {
            messages.push({
                id: message.id,
                role: 'user',
                parts: [{ type: 'text', text: wrapCompactionSummary(summary) }],
                metadata: { isCompactionSummary: true },
            });
        }
        return;
    }
    // ...
}
```

**修复**：引入 `summarySlot` 变量，记录第一个被压缩行（`isCompacted`）或完全被部分压缩吞噬的行在 `messages` 中的目标位置。当遇到指示行时，使用 `splice(summarySlot ?? messages.length, 0, summaryMessage)` 将摘要插入到**第一个被替换行原本应在的位置**，而非指示行位置。摘要生成逻辑抽取为 `summaryMessageOf`，不再在 `pushRow` 中处理。

```typescript
// 修复代码
export function buildEffectiveMessages(rows: CompactionViewRow[]): UIMessage[] {
    const messages: UIMessage[] = [];
    // An indicator row sits where the thread ENDED when it was written, but its
    // summary stands in for rows that came before the kept tail. Emitting it at
    // the indicator's position put the summary AFTER the tail on the wire (the
    // model read "what happened earlier" last, and the next compaction never
    // recognised it as a leading summary to merge). Remember where the first
    // row this summary replaced would have been and splice it in there.
    let summarySlot: number | null = null;

    for (const row of rows) {
        if (row.metadata?.isCompacted) {
            summarySlot ??= messages.length;
            continue;
        }

        if (row.metadata?.isCompactionIndicator) {
            const summaryMessage = summaryMessageOf(row);
            if (summaryMessage) messages.splice(summarySlot ?? messages.length, 0, summaryMessage);
            summarySlot = null;
            continue;
        }

        const compactedPartsBefore = partialCompactionOffset(row);
        if (compactedPartsBefore === null) {
            // ...
        }
        const parts = row.message.parts || [];
        // The boundary swallowed every part: the row is effectively dead.
        summarySlot ??= messages.length;
        if (compactedPartsBefore >= parts.length) continue;
        pushRow(messages, row, { ...row.message, parts });
    }
    return messages;
}

function summaryMessageOf(row: CompactionViewRow): UIMessage | null {
    const summary = row.metadata?.compactionSummary;
    if (typeof summary !== 'string' || summary.trim().length === 0) return null;
    return {
        id: row.message.id,
        role: 'user',
        parts: [{ type: 'text', text: wrapCompactionSummary(summary) }],
        metadata: { isCompactionSummary: true },
    };
}
```

---

### 问题 2：手动压缩不识别前导摘要载体

**文件**: `electron/context-compactor.ts`

**问题**：`findWithinTurnPartSplit` 在查找回合内部分（turn part）分割点时，要求列表中第一个消息必须是真实的用户消息作为回合起点。经过上一轮压缩后，持久化状态为 `[summary, partial bubble]`，其中 summary 是 `role: 'user'` 但带有 `metadata.isCompactionSummary: true` 的载体。原逻辑不认可这个载体为有效回合起始，导致对已压缩过的线程手动压缩时返回 `null`，压缩功能完全失效。

**修复**：将前导摘要载体视为合法回合槽位，当列表中没有真实回合起点时，允许摘要载体作为 `turnStartIndex = 0` 进行分割，从而支持对 `[summary, partial bubble]` 形态的压缩。同时，在合并时旧摘要载体被折叠进新摘要，而不是重复保留。

测试验证：

```typescript
// 修复后新增测试
const carrier = (id: string) =>
    asUIMessage({
        id,
        role: 'user',
        parts: [{ type: 'text', text: '<context_from_earlier_conversation>\nOLD SUMMARY\n</context_from_earlier_conversation>' }],
        metadata: { isCompactionSummary: true },
    });

it('treats a leading summary carrier as the turn slot when there is no real turn start', () => {
    const messages = [carrier('ind1'), giantAssistant('a1', 40)];
    const split = findWithinTurnPartSplit(messages, 0, 1_500);
    expect(split).not.toBeNull();
    expect(split!.turnStartIndex).toBe(0);
    expect(split!.messageIndex).toBe(1);
});
```

---

### 问题 3：Claude CLI 模型用量会计错误

**文件**: `electron/claude-cli-model.ts`

**问题**：`runClaude` 在解析 Claude CLI 的流式输出时，`result` 事件的 `usage` 字段是整个 `claude -p` 运行期间**所有 API 调用的累计总和**（实测：`cache_read 79,991 = 18,531 + 29,576 + 31,884` 三次调用之和）。该 usage 被直接作为 finish 事件的 `usage` 上报给上层。上下文仪表盘和压缩触发器依赖此 usage 判断当前上下文大小，累计值会把 32k 的上下文膨胀为 94k，导致在实际远离窗口时错误触发压缩。

```typescript
// 问题代码
case 'result': {
    // ...
    const usage = evt.usage ? mapUsage(evt.usage) : (finalUsage ?? mapUsage(undefined));
    finishWith(mapFinishReason(evt.stop_reason ?? finalStop, evt.subtype), usage);
    return;
}
```

**修复**：在 `assistant` 事件中捕获每次 API 调用的 usage（`if (evt.message?.usage) finalUsage = mapUsage(evt.message.usage)`），优先使用最后一次调用的 usage 作为 finish usage；仅当流中没有任何按调用 usage 时，才回退到 `result` 的累计 usage。

```typescript
// 修复代码
case 'assistant': {
    // Per-call usage (output_tokens still partial here); message_delta
    // refines it when partial streaming is on.
    if (evt.message?.usage) finalUsage = mapUsage(evt.message.usage);
    // ...
}
// ...
case 'result': {
    // ...
    // Prefer the last call's usage over the run-cumulative result usage.
    const usage = finalUsage ?? (evt.usage ? mapUsage(evt.usage) : mapUsage(undefined));
    finishWith(mapFinishReason(evt.stop_reason ?? finalStop, evt.subtype), usage);
    return;
}
```

---

### 问题 4：子代理循环从不压缩

**文件**: `electron/tools/agentExecutor.ts`、新增 `electron/tools/subagentCompaction.ts`

**问题**：Task 工具委派子代理执行时，子代理拥有独立的上下文循环。一个读取十篇文档的委派，在真实 64k 窗口下向模型发送了 66,360 tokens，但系统中不存在任何子代理压缩逻辑。父线程的压缩触发算术没有被接入通用的 `streamText prepareStep`，导致子代理上下文无限增长，最终超出窗口限制。

**修复**：新增 `electron/tools/subagentCompaction.ts`，将父线程的触发算术（实测用量锚点 + 阈值判断 + 防抖机制）接入通用 `streamText prepareStep`，通过 `compactModelMessages` 对子代理消息列表进行压缩。SDK 会将压缩后的列表携带到后续步骤中。实测修复后：step 7 当前用量 52,342 超过触发阈值 51,200，压缩 15 条消息中的 11 条，下一次请求从约 50k 降至 25,620；最大线上输入 45,123 ≤ 64k；仪表盘 18,981 与线上一致。

---

### 问题 5：压缩触发阈值使用字符启发式，高估约 30%

**文件**: `electron/context-compactor.ts`、`electron/server.ts`

**问题**：预请求压缩检查使用纯字符数占比估算上下文使用率，对重复性散文过度计数（>30% 偏差）。一个实际 45.8k / 71.5% 的线程被估算为 "81.2%"，触发了本不应发生的压缩，导致模型丢失了尚在窗口内的可用上下文。`prepareStep` 也会重新估算整个消息列表，而不是使用上一次请求的实测用量加新增消息估计，进一步放大误差。

**修复**：预请求检查改为镜像仪表盘逻辑：以当前上下文中最后生成的 bubble 为锚点（`liveTurnMessageId` 感知，跳过已压缩行），只对锚点之后追加的消息进行估计。`prepareStep` 改为使用上一次请求的实测 usage 加上最后一步工具结果，而非重新估算整个列表；每一步输出一行带有 provider 自身数字的日志。实测校准后为 72.8%，与线上一致，不再出现虚假压缩。

---

### 问题 6：摘要生成器存储 `<analysis>` 内部草稿并可能超出输出上限

**文件**: `electron/context-compactor.ts`、`electron/database-schema.ts`

**问题**：摘要模型可能输出包含 `<analysis>` 标签的内部推理草稿，该内容不应出现在用户可见的上下文摘要中，但旧实现直接存储。此外，摘要请求的提示词可能包含约 3,000 词以上内容，导致模型输出达到上限而被截断，部分摘要丢失。

**修复**：

- 存储前剥离 `<analysis>` 块；
- 将提示词上限设定为约 3,000 词；
- 当模型仍达到输出上限时，移除分析结构并采用 1,500 词的硬上限重试一次（仅当重试仍被截断时才保留下一次的部分内容）；
- 旧存储摘要中包含 `<analysis>` 的，在合并前先剥离；
- `fixedOverheadTokens`（系统提示词 + 工具）持久化到线程元数据，确保压缩目标和仪表盘在重启后仍能存活；`savedTokens` 基于真实 usage 而非线上减估计值计算。

---

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `7402016c` | fix(compaction): make mid-turn, turn-end and manual compaction agree with the wire |
| `69a81802` | fix(compaction): anchor every trigger on measured usage, and compact subagent loops |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **摘要顺序颠倒** | 严重 | 模型先读正文后读摘要，理解上下文错乱，且下次压缩无法合并前导摘要 |
| **手动压缩失效** | 高 | 已压缩过的线程无法再次手动压缩，用户点击无响应 |
| **子代理上下文溢出** | 严重 | Task 委派读取大量文档时输入超出模型窗口，可能导致请求失败或静默截断 |
| **错误触发压缩** | 高 | 累计用量/字符启发式导致远离窗口的线程被压缩，损失仍可用的上下文 |
| **上下文计量失真** | 中 | 仪表盘显示错误用量，用户误判上下文占用情况 |
| **摘要包含内部草稿** | 中 | `<analysis>` 内部推理泄漏到持久化摘要中，污染后续上下文 |

## 经验教训

### 1. 摘要载体是线协议的一部分，不是普通 UI 行

指示行是压缩发生时的线程快照，其存储位置（线程末尾）不等于摘要应该注入的位置。构建发送给模型的有效消息时，必须根据**被替换行原本的位置**将摘要拼接到正确位置。将 UI 行和线协议消息的语义混为一谈，会导致模型读取顺序错误和后续压缩无法识别摘要。

**行动项**: 为 `buildEffectiveMessages` 建立线协议黄金测试，覆盖摘要放置、部分压缩行、多次压缩合并等场景。

### 2. 用量数据的语义必须与使用场景匹配

`claude-cli-model` 的 `result` usage 是运行累计成本，而不是最后一次请求的上下文大小。压缩触发器和上下文仪表盘需要的是后者。使用错误的 usage 来源会将 32k 上下文膨胀为 94k，导致严重的虚假压缩。必须明确每个 provider 上报的 usage 语义，并在关键路径上使用正确的值。

**行动项**: 对所有模型 provider 的 usage 上报路径进行审计，编写单元测试验证每条路径的 usage 语义，并在文档中声明。

### 3. 子代理是独立上下文，必须纳入压缩策略

Task 工具的子代理拥有独立的上下文循环，父线程的压缩策略不会自动覆盖子代理。工具调用循环会产生大量工具结果，规模可能轻易超过模型窗口。必须在所有通用 `streamText` 调用中统一接入压缩触发逻辑，而不是只覆盖主线程。

**行动项**: 将子代理压缩模块推广到所有可能产生长上下文的工具执行路径，并添加集成测试验证子代理在读取大量文档时不会溢出窗口。

### 4. 启发式估计必须与实测数据对照

纯字符数估计 token 会在重复性文本上产生约 30% 的偏差，触发不必要的压缩。任何用于关键决策（如压缩触发）的估算都必须与 provider 返回的实测 usage 进行对照，并优先使用实测数据作为锚点。

**行动项**: 逐步用 provider 实测 usage 替换所有基于字符数或消息数的估算逻辑；为估算算法建立精度基准测试。

## 预防措施

### 短期

- [ ] 为 `buildEffectiveMessages` 添加线协议黄金测试，覆盖摘要放置、部分压缩行和多次压缩场景
- [ ] 为 `claude-cli-model` 添加 usage 语义单元测试，确保 finish usage 报告最后一次调用而非累计值
- [ ] 为子代理压缩添加触发、估算、防抖和回退单元测试
- [ ] 验证所有已存储摘要中不再包含 `<analysis>` 块，并添加校验逻辑阻止未来写入
- [ ] 确保 `fixedOverheadTokens` 持久化到线程元数据并在重启后正确恢复

### 长期

- [ ] 重构上下文压缩架构，将主线程和子代理的触发、估算、持久化逻辑统一到单一模块
- [ ] 建立 provider 无关的 usage 测量接口，统一各 provider 的 usage 上报语义
- [ ] 使用真实模型和记录代理进行持续的线协议验证，确保每次改动后摘要位置和用量计算与线上一致
- [ ] 实现压缩触发器的自适应校准机制，根据历史实测偏差自动调整估算参数

## 相关文档

- `electron/compaction-view.ts` - 构建有效消息及摘要放置逻辑
- `electron/compaction-view.test.ts` - 摘要放置和部分压缩行测试
- `electron/context-compactor.ts` - 压缩核心逻辑、触发估算、`findWithinTurnPartSplit`
- `electron/context-compactor.test.ts` - 压缩核心测试，包括前导摘要载体和 `keptAssistantStepCount`
- `electron/claude-cli-model.ts` - Claude CLI 模型流式输出解析及 usage 上报
- `electron/claude-cli-model.test.ts` - Claude CLI usage 语义测试
- `electron/server.ts` - 服务端压缩集成、预请求检查、持久化边界
- `electron/tools/agentExecutor.ts` - Task 子代理执行逻辑
- `electron/tools/subagentCompaction.ts` - 新增子代理压缩模块
- `electron/tools/subagentCompaction.test.ts` - 子代理压缩测试
- `electron/database-schema.ts` - 线程元数据 schema（持久化 `fixedOverheadTokens`）