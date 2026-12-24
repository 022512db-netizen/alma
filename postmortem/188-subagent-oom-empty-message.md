# Postmortem: 子代理流式内存溢出与空结果消息修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-188 |
| **严重级别** | P1 - 高（稳定性与数据完整性） |
| **影响范围** | 所有在子代理流式执行期间的操作，特别是 Windows 平台用户以及所有依赖子代理完成反馈的交互流程 |
| **发生时间** | 2026-08-07 |
| **持续时间** | <1 小时（修复窗口：14:53 ~ 15:49，约 56 分钟），但问题根因已存在较长时间 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个独立但均与子代理执行相关的问题：

1. **内存溢出（OOM）导致应用崩溃**：在子代理流式输出期间，`SubagentDeltaTracker` 在每一个流式块（chunk）到达时，都会对整个消息对象进行深度克隆（`JSON.parse(JSON.stringify())`）并再次执行全量序列化。当工具返回的结果中包含大量 base64 截图或可访问性树时，单条消息可达数 MB。多个子代理并行流式执行时，每秒产生数百 MB 的垃圾内存分配，最终导致 V8 引擎触发 `partition_alloc::TerminateBecauseOutOfMemory`，应用直接崩溃退出。该问题在 Windows 平台上尤为致命，表现为应用“无响应然后自行退出”。

2. **空结果消息误导父代理**：当子代理任务执行完毕但没有产生任何最终文本输出时，系统会返回一个无意义的字符串 `"Task completed successfully."`。父代理接收到此消息后，无法区分“真正完成并有产出的任务”与“没有产出的空任务”，从而可能基于零信息继续后续步骤，造成任务链信息缺失或错误决策。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-07 14:53 | 修复子代理空结果时返回无意义“成功”消息的问题 | `b2baf051` |
| 2026-08-07 15:49 | 修复子代理每个流式块均深度克隆整个消息导致的内存溢出 | `78070451` |

## 根因分析

### 问题 1：流式热路径中全量深拷贝导致内存溢出

**文件**: `electron/tools/agentExecutor.ts`

**问题**：`SubagentDeltaTracker.computeDeltas` 在每一次收到流式数据块时被调用。该函数在比较新旧消息部分之后，为了更新内部状态，对当前所有部分（`currentParts`）进行了完整的深度克隆（`JSON.parse(JSON.stringify(p))`）以及额外的全量序列化（`JSON.stringify(p)`）。当消息包含大对象（如截图、可访问性树）时，单次调用产生的临时对象可达数十 MB。多个子代理并发流式输出时，内存分配压力迅速超过 V8 堆限制，导致进程被操作系统杀死。

```typescript
// 问题代码 —— 每块都执行昂贵操作
computeDeltas(threadId: string, messageId: string, currentParts: UIPart[]): MessageDelta[] {
    // ... 比较逻辑 ...

    // 更新状态：两次完整遍历 currentParts
    this.lastParts = currentParts.map(p => JSON.parse(JSON.stringify(p)));
    this.lastPartsJson = currentParts.map(p => JSON.stringify(p));

    return deltas;
}
```

**修复**：利用比较步骤中已经计算好的 JSON 字符串。不再进行深度克隆，也不再二次序列化。直接将比较时缓存的 JSON 数组赋值给 `lastPartsJson`，并将 `lastParts` 直接引用 `currentParts`（因为后续比较只读取 JSON 字符串，对部分对象不进行修改）。此修复将每次 chunk 的内存分配从“全量 × 2”降为“仅新增部分”，彻底消除了 OOM 隐患。

```typescript
// 修复代码 —— 复用比较时生成的 JSON，无深拷贝
computeDeltas(threadId: string, messageId: string, currentParts: UIPart[]): MessageDelta[] {
    const deltas: MessageDelta[] = [];
    const currJsonByIndex: string[] = new Array(currentParts.length);
    // ... 比较过程中 currJsonByIndex[i] = JSON.stringify(...) 并缓存 ...
    
    // 状态更新：复用已生成的 JSON，直接引用原数组
    this.lastPartsJson = currJsonByIndex;
    this.lastParts = currentParts;
    return deltas;
}
```

### 问题 2：空结果返回无意义占位符

**文件**: `electron/tools/agentExecutor.ts`

**问题**：`executeAgent` 函数在获取子代理最终文本时，若 `finalResult.text` 为空，则使用硬编码字符串 `"Task completed successfully."` 作为替代返回值。该字符串不包含任何关于子代理执行情况的信息（如工具调用数量、结束原因等），对父代理而言是一个“虚假成功”信号。当子代理确实执行了操作但未生成摘要时，父代理会被误导，认为任务已圆满完成。

```typescript
// 问题代码
const finalResult = await result;
const finalText = (await finalResult.text) || 'Task completed successfully.';
```

**修复**：引入独立的纯函数 `describeEmptySubagentResult`，负责根据子代理的实际执行记录（调用的工具名称与次数、执行步数、结束原因）生成具有明确诊断意义的返回文本。文本明确指出结果为“未完成”（INCOMPLETE），并提示可能需重新运行或检查变更。同时，若子代理因达到输出长度限制（`finishReason: 'length'`）而中断，也会特别说明，以便父代理采取不同策略。

```typescript
// 修复代码
const producedText = await finalResult.text;
let finalText = producedText;
if (!finalText) {
    // 提取工具名、步数、结束原因等信息
    finalText = describeEmptySubagentResult({ toolNames, finishReason: reason, steps: stepCount });
    console.warn(`[Subagent] produced no final text; returning an explanatory result instead ...`);
}
```

```typescript
// emptySubagentResult.ts 核心逻辑
export function describeEmptySubagentResult(opts: { toolNames: string[]; finishReason?: string; steps: number }): string {
    const parts: string[] = ['The subagent finished without writing a final answer.'];
    // 汇总工具调用情况
    if (opts.toolNames.length > 0) {
        const counted = new Map<string, number>();
        for (const n of opts.toolNames) counted.set(n, (counted.get(n) ?? 0) + 1);
        const summary = [...counted.entries()].map(([n, c]) => (c > 1 ? `${n}×${c}` : n)).join(', ');
        parts.push(`It ran ${opts.toolNames.length} tool call(s) over ${opts.steps} step(s): ${summary}.`);
    }
    // 突出输出限制导致的中断
    if (opts.finishReason === 'length') {
        parts.push('That means it hit the output limit mid-thought — re-run with a narrower task.');
    }
    parts.push('Treat this as an INCOMPLETE result: inspect what it changed, or re-run with a more specific instruction.');
    return parts.join(' ');
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b2baf051` | 用信息完备的运行时摘要替换无意义空结果占位符，使父代理能准确获知子代理执行情况 |
| `78070451` | 移除流式 delta 追踪中的全量深拷贝与二次序列化，消除大消息并行处理时的内存溢出崩溃 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **应用崩溃** | 高 | Windows 用户在子代理处理大型工具结果（如截图、长文本）时，应用可能突然无响应并退出，丢失当前工作 |
| **任务链完整性破坏** | 高 | 父代理收到无意义的 “成功” 反馈后，会跳过对子代理产出的检查，导致后续步骤基于空信息执行，可能产生错误或遗漏 |
| **调试困难** | 中 | 子代理空返回时缺乏工具调用统计，用户/开发者无法快速判断执行了哪些操作，排错时间增加 |

## 经验教训

### 1. 流式处理热路径禁止 O(N) 全量复制

在每一个流式数据块上对整个累积状态进行深拷贝或序列化是致命的反模式。尤其是当数据可能包含大对象时，这将导致内存分配速率呈指数级增长。

**行动项**：审计所有 WebSocket/SSE 流式处理中的状态更新逻辑，确保只对增量数据做复制或计算，复用已在比较过程中产生的中间结果。

### 2. 失败或成功信号必须携带可操作信息

返回 `"成功"` 或 `"失败"` 这样的无上下文字符串会掩盖关键细节，导致调用方无法做出正确决策。任何状态信号都应包含足够的元数据（计数、原因、标识）。

**行动项**：检查所有可能返回占位符字符串的地方，将这些字符串替换为由数据驱动生成的描述性信息，并确保每个返回路径都能让消费者明确下一步动作。

### 3. 隔离纯逻辑并添加针对性单元测试

`emptySubagentResult.ts` 被设计为纯模块，可以独立于 Electron 环境进行测试。这使得修复后的行为永远不会悄悄回归到无意义的字符串。同样，`SubagentDeltaTracker` 的测试验证了每个 chunk 的 JSON.stringify 调用次数，能够捕获性能回退。

**行动项**：将关键业务逻辑抽取为纯函数，并编写针对性能特征（如函数调用次数、内存分配模式）的断言测试，作为回归屏障。

## 预防措施

### 短期
- [ ] 对 `SubagentDeltaTracker` 增加内存分配监控，设置每条消息最大内存阈值并触发告警
- [ ] 检查其他所有 AI 流式处理管道中的 `JSON.parse(JSON.stringify())` 或重复 `JSON.stringify` 用法，立即替换
- [ ] 在 CI 中添加内存泄漏检测步骤，模拟大型工具结果并观察堆快照

### 长期
- [ ] 引入结构化日志记录子代理结束时的统计信息（工具、步数、截断原因），发送到可观测平台
- [ ] 建立 SDK/框架层的流式数据最佳实践文档，明确规定禁止在 `onChunk` 回调中进行阻塞或 O(N*M) 的操作
- [ ] 实现子代理执行结果的标准化 schema，父代理通过结构化字段（而非字符串解析）来判断是否完成、是否被截断

## 相关文档

- `electron/tools/agentExecutor.ts` - 子代理执行器，包含 delta 追踪器和空结果处理逻辑
- `electron/tools/emptySubagentResult.ts` - 空结果描述生成模块（新文件）
- `electron/tools/emptySubagentResult.test.ts` - 空结果逻辑的单元测试
- `electron/tools/subagentDeltaTracker.test.ts` - Delta 追踪器性能与正确性测试