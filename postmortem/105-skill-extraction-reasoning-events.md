# Postmortem: 技能提取与推理事件流触发异常

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-105 |
| **严重级别** | P1 - 高严重（核心功能异常，影响自动化能力与流式稳定性） |
| **影响范围** | 使用自动技能提取功能的非隐身线程用户；使用 Copilot GPT-5.4 Responses API 且返回 reasoning 项目的流式会话用户 |
| **发生时间** | 2026-04-09 15:11 ~ 2026-04-09 15:50 |
| **持续时间** | 约 39 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个相互独立但同日暴露的缺陷，均出现在 AI 会话后处理与流式事件兼容层中。

第一类问题发生在**自动技能提取（Auto Skill Extraction）触发逻辑**。系统原先只统计“当前轮次”中的工具调用数量，并以此决定是否触发技能提取分析。这意味着：对于那些通过多轮、渐进式、小步执行逐渐完成的复杂任务，虽然整个线程累计已经包含足够多的工具调用和可复用模式，但由于单轮工具调用数不足，技能提取始终不会触发。结果是用户完成了明显可沉淀为技能的工作流，却看不到技能自动生成，功能表现为“偶发不触发”“长对话越不容易提取”，与实际任务复杂度不一致。

第二类问题发生在**Responses API 的 reasoning 流式事件兼容处理**。Copilot GPT-5.4 在部分情况下会直接发送 `response.output_item.done`（类型为 reasoning），但缺少预期中的 `response.output_item.added` 事件。下游 `@ai-sdk/openai` 假设 reasoning item 一定先被 added，再被 done，因此在收到这种不完整事件序列时会访问未初始化状态，触发 `TypeError`（如 `summaryParts` 为 `undefined`）。对用户而言，这会表现为流式响应中断、推理内容无法正常展示，严重时影响整次响应完成。

综合来看，此次事故不是单一代码错误，而是两个典型的系统性问题：
1. **触发条件设计错误**：将线程级语义问题降维成单轮统计，导致自动化行为失真。
2. **对上游协议过度信任**：兼容层只修补了 reasoning delta 事件分支，未覆盖 `output_item.done` 这一同样可能缺失前置 added 的路径，导致流式状态机不完整。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-09 15:11 | 修复技能提取仅按当前轮次工具调用触发的问题，改为线程累计统计与线程级去重 | `96ed51af` |
| 2026-04-09 15:50 | 修复 reasoning 在缺失 `output_item.added` 时导致流式解析崩溃的问题 | `d2d080e1` |

## 根因分析

### 问题 1：技能提取触发条件错误地绑定到“当前轮次”而非“整个线程”

**文件**: `electron/server.ts`

**问题**：  
`analyzeAndExtractSkill` 之前由调用方传入 `messages` 和 `toolCallsCount`，其中 `toolCallsCount` 实际来源于当前轮次的 `toolTimingTracker.durations.size`。这导致系统只关注一次生成过程中的工具调用数，而忽略线程中此前已发生的大量工具调用。对于“多轮逐步完成”的任务，这一设计会长期低估任务复杂度，使技能提取阈值判断失真。

```typescript
// 问题代码
private async analyzeAndExtractSkill(
    threadId: string,
    messages: Array<{ role: string; parts?: Array<{ type: string; text?: string; toolName?: string; result?: unknown }> }>,
    toolCallsCount: number,
    messageStorageId: string
): Promise<void> {
    const startTime = performance.now();

    // Check settings
    const settings = configManager.getAutoSkillExtractionSettings();
    if (!settings.enabled) {
        console.log('[SkillExtraction] Disabled in settings');
        return;
    }

    // Only trigger for "long tasks" with enough tool calls
    if (toolCallsCount < settings.minToolCalls) {
        console.log(`[SkillExtraction] Skipping - only ${toolCallsCount} tool calls (min: ${settings.minToolCalls})`);
        return;
    }
```

并且调用入口明确传入了当前轮次的工具计数：

```typescript
// 问题代码
this.analyzeAndExtractSkill(threadId, freshMessages, toolTimingTracker.durations.size, messageStorageId).catch(err => {
    console.error('[SkillExtraction] Background skill extraction failed:', err);
});
```

**修复**：  
将技能提取触发改为**线程级累计工具调用统计**。方法不再依赖调用方传入当前轮次数据，而是在内部主动查询该线程全部消息，遍历所有 `tool-invocation` part 计算总量。这样可以正确识别跨多轮逐步积累而形成的复杂任务。

```typescript
// 修复代码
private async analyzeAndExtractSkill(threadId: string, messageStorageId: string): Promise<void> {
    const startTime = performance.now();

    // Check settings
    const settings = configManager.getAutoSkillExtractionSettings();
    if (!settings.enabled) {
        console.log('[SkillExtraction] Disabled in settings');
        return;
    }

    // Check if thread is incognito
    const thread = databaseService.getThreadById(threadId);
    if (thread?.isIncognito) {
        console.log('[SkillExtraction] Skipping - thread is incognito');
        return;
    }

    // Count cumulative tool calls across the entire thread
    const dbMessages = databaseService.getMessagesByThreadId(threadId);
    let totalToolCalls = 0;
    for (const msg of dbMessages) {
        if (!msg.message.parts) continue;
        for (const part of msg.message.parts) {
            if (part.type === 'tool-invocation') totalToolCalls++;
        }
    }

    if (totalToolCalls < settings.minToolCalls) {
        console.log(`[SkillExtraction] Skipping - only ${totalToolCalls} cumulative tool calls (min: ${settings.minToolCalls})`);
        return;
    }
```

调用入口也同步简化：

```typescript
// 修复代码
this.analyzeAndExtractSkill(threadId, messageStorageId).catch(err => {
    console.error('[SkillExtraction] Background skill extraction failed:', err);
});
```

**根因总结**：  
这是一个典型的**指标选择错误**。产品目标是识别“线程中是否形成了可复用工作流”，但实现却使用了“当前轮次工具调用数”这一局部指标。局部指标与目标语义不一致，导致系统在多轮任务场景下系统性漏判。

---

### 问题 2：去重逻辑粒度错误，导致技能提取分析既可能漏触发，也可能重复触发

**文件**: `electron/server.ts`, `electron/database-schema.ts`

**问题**：  
原有逻辑仅检查“当前消息是否已分析”：

```typescript
// 问题代码
// Check if already analyzed for this message
const existingMessage = databaseService.getMessageById(messageStorageId);
if (existingMessage?.metadata?.skillExtractionAnalyzed) {
    console.log(`[SkillExtraction] Skipping - already analyzed for message ${messageStorageId}`);
    return;
}
```

这种设计的问题在于，技能提取分析的对象其实是**整个线程的累计行为模式**，但去重却落在**单条消息**上。结果有两类异常：

1. 如果同一线程后续又新增若干工具调用，理论上应该重新分析，但单条消息级标记无法表达“距离上次线程分析又积累了多少新调用”；
2. 如果每轮都写入新消息，则每条消息都可能各自触发一次线程级分析，造成重复分析和资源浪费。

**修复**：  
新增 `skillExtractionToolCallCount` 元数据字段，将“分析时线程累计工具调用数”持久化到消息 metadata 中，并通过扫描线程历史消息找出最近一次分析所对应的累计值。之后以“新增工具调用数是否再次达到阈值”作为线程级重触发条件。

```typescript
// 修复代码
export interface ChatMessageMetadata {
    // Auto skill extraction
    skillExtractionAnalyzed?: boolean;
    skillExtractionAnalyzedAt?: string;
    skillExtractionToolCallCount?: number; // cumulative tool calls at time of analysis
    extractedSkill?: {
        id: string;
        name: string;
```

```typescript
// 修复代码
// Thread-level dedup: find the most recent analysis and check if enough new tool calls have accumulated
let lastAnalyzedToolCallCount = 0;
for (const msg of dbMessages) {
    if (msg.metadata?.skillExtractionAnalyzed && msg.metadata.skillExtractionToolCallCount) {
        lastAnalyzedToolCallCount = Math.max(lastAnalyzedToolCallCount, msg.metadata.skillExtractionToolCallCount);
    }
}

const newToolCalls = totalToolCalls - lastAnalyzedToolCallCount;
if (lastAnalyzedToolCallCount > 0 && newToolCalls < settings.minToolCalls) {
    console.log(
        `[SkillExtraction] Skipping - only ${newToolCalls} new tool calls since last analysis at ${lastAnalyzedToolCallCount} (need ${settings.minToolCalls})`
    );
    return;
}
```

同时统一构造分析元数据，确保成功、跳过、失败路径都记录同一份线程级分析快照：

```typescript
// 修复代码
const analysisMetadata = {
    skillExtractionAnalyzed: true,
    skillExtractionAnalyzedAt: new Date().toISOString(),
    skillExtractionToolCallCount: totalToolCalls,
};
```

**根因总结**：  
这是一个**状态归属层级设计错误**。分析对象是线程，去重状态却挂在消息上，造成“业务对象”和“状态对象”不一致。修复通过在消息 metadata 中持久化线程级分析快照，弥补了现有数据结构限制，但更深层教训是：状态归属必须与业务语义一致。

---

### 问题 3：会话摘要策略对长线程不友好，旧实现无法兼顾上下文连续性与近期细节

**文件**: `electron/skill-extraction.ts`

**问题**：  
旧版 `buildConversationSummary` 对所有消息采用同一种线性压缩策略：遍历全部消息，提取文本和工具项，文本统一截断后拼接，再整体按总长度截断。这样的问题包括：

1. **近期上下文不突出**：最新几轮决定当前任务模式的关键信息，可能被早期内容稀释；
2. **整体截断不稳定**：长线程达到上限后，尾部最近消息有可能被截掉或细节不足；
3. **旧上下文保留过多，近期细节保留不足**：不利于 LLM 判断当前工作流是否值得抽取。

```typescript
// 问题代码
export function buildConversationSummary(
    messages: Array<{ role: string; parts?: Array<{ type: string; text?: string; toolName?: string; result?: unknown }> }>
): string {
    const lines: string[] = [];

    for (const msg of messages) {
        if (!msg.parts) continue;

        for (const part of msg.parts) {
            if (part.type === 'text' && part.text) {
                const role = msg.role === 'user' ? 'User' : 'Assistant';
                // Truncate very long text parts
                const text = part.text.length > 2000 ? part.text.substring(0, 2000) + '...' : part.text;
                lines.push(`**${role}:** ${text}`);
            } else if (part.type === 'tool-invocation' || part.type === 'tool-result') {
                if (part.toolName) {
                    lines.push(`**Tool:** ${part.toolName}`);
                }
            }
        }
    }

    // Cap total summary length
    const summary = lines.join('\n\n');
    if (summary.length > 15000) {
        return summary.substring(0, 15000) + '\n\n...(truncated)';
    }
    return summary;
}
```

**修复**：  
改为**按时间分层的摘要策略**：  
- 较早消息只保留简短文本摘录和工具名，设置更紧的每段长度与总量上限；
- 最近 8 条消息保留更高细节度；
- 最终按 section 组织，显式区分 Earlier Context 与 Recent Conversation。

```typescript
// 修复代码
export function buildConversationSummary(
    messages: Array<{ role: string; parts?: Array<{ type: string; text?: string; toolName?: string; result?: unknown }> }>
): string {
    // Split into earlier context and recent conversation
    const RECENT_COUNT = 8;
    const splitAt = Math.max(0, messages.length - RECENT_COUNT);
    const earlier = messages.slice(0, splitAt);
    const recent = messages.slice(splitAt);

    const sections: string[] = [];

    // Earlier context — condensed: short text excerpts + tool names only
    if (earlier.length > 0) {
        const earlyLines: string[] = [];
        for (const msg of earlier) {
            if (!msg.parts) continue;
            for (const part of msg.parts) {
                if (part.type === 'text' && part.text) {
                    const role = msg.role === 'user' ? 'User' : 'Assistant';
                    const text = part.text.length > 300 ? part.text.substring(0, 300) + '...' : part.text;
                    earlyLines.push(`${role}: ${text}`);
                } else if (part.type === 'tool-invocation' && part.toolName) {
                    earlyLines.push(`[Tool: ${part.toolName}]`);
                }
            }
        }
        if (earlyLines.length > 0) {
            const earlyText = earlyLines.join('\n');
            const capped = earlyText.length > 3000 ? earlyText.substring(0, 3000) + '\n...' : earlyText;
            sections.push(`## Earlier Context (${earlier.length} messages, condensed)\n\n${capped}`);
        }
    }

    // Recent conversation — full detail
    if (recent.length > 0) {
        const recentLines: string[] = [];
        for (const msg of recent) {
            if (!msg.parts) continue;
            for (const part of msg.parts) {
                if (part.type === 'text' && part.text) {
                    const role = msg.role === 'user' ? 'User' : 'Assistant';
                    const text = part.text.length > 3000 ? part.text.substring(0, 3000) + '...' : part.text;
                    recentLines.push(`**${role}:** ${text}`);
                } else if (part.type === 'tool-invocation' && part.toolName) {
                    recentLines.push(`**Tool:** ${part.toolName}`);
                }
            }
        }
        sections.push(`## Recent Conversation (${recent.length} messages)\n\n${recentLines.join('\n\n')}`);
    }

    const summary = sections.join('\n\n---\n\n');
    if (summary.length > 18000) {
        return summary.substring(0, 18000) + '\n\n...(truncated)';
    }
    return summary;
}
```

**根因总结**：  
这不是直接导致崩溃的 bug，但它是导致技能提取表现不稳定的重要背景因素。根本原因是摘要构造缺少**面向任务识别的上下文优先级设计**，未区分“长期背景”和“最新关键操作”。

---

### 问题 4：对上游 Responses API 事件顺序的假设不成立，导致 reasoning 流式解析崩溃

**文件**: `electron/network.ts`

**问题**：  
兼容层原先只跟踪已经出现过的 reasoning item，并针对某些 `response.reasoning_*` delta 路径做补丁，但没有处理另一条异常路径：上游可能直接发送 `response.output_item.done`，且其中包含一个此前从未 `added` 过的 reasoning item。下游 SDK 在没有初始化该 item 的情况下处理 done 事件，就会触发未定义状态错误。

原先代码只是在收到正常 added 时记录已见 item：

```typescript
// 问题代码
if (
    data &&
    data.type === 'response.output_item.added' &&
    data.item &&
    data.item.type === 'reasoning' &&
    data.item.id
) {
    seenReasoningItems.add(data.item.id);
}
```

但并没有在 `output_item.done` 上补齐缺失的 `output_item.added`。

**修复**：  
在 transform 中增加对 `response.output_item.done` 的守卫：如果事件类型为 reasoning，且 item id 从未见过，则先注入一个伪造的 `response.output_item.added` 事件，再继续让后续 done 事件流过。这保证下游状态机始终满足“先 added，后 done”的最小协议。

```typescript
// 修复代码
if (data && data.type === 'response.output_item.added' && data.item && data.item.type === 'reasoning' && data.item.id) {
    seenReasoningItems.add(data.item.id);
}
```

```typescript
// 修复代码
// 4. Fix Copilot Responses API sending output_item.done for reasoning
// without a preceding output_item.added — inject the missing added event.
if (
    data &&
    data.type === 'response.output_item.done' &&
    data.item &&
    data.item.type === 'reasoning' &&
    data.item.id &&
    !seenReasoningItems.has(data.item.id)
) {
    seenReasoningItems.add(data.item.id);
    const fakeItemAdded = {
        type: 'response.output_item.added',
        item: {
            id: data.item.id,
            type: 'reasoning',
            encrypted_content: '',
        },
    };
    const injectedLine = `data: ${JSON.stringify(fakeItemAdded)}`;
    emitSSEDebug(injectedLine, 'injected');
    controller.enqueue(encoder.encode(injectedLine + '\n'));
}
```

**根因总结**：  
这是一个典型的**协议兼容性假设错误**。系统默认上游一定遵守完整事件生命周期，但现实中不同供应商/代理层会发送“语义上足够、结构上不完整”的事件流。兼容层必须以“容错状态机”而非“理想协议解析器”方式实现。

---

### 问题 5：补丁覆盖面不完整，只修 reasoning delta，遗漏 reasoning 完成事件

**文件**: `electron/network.ts`

**问题**：  
从 commit 描述可以看出，系统“已有 patch”此前只覆盖了 `response.reasoning_*` delta 事件。也就是说，开发已经意识到上游在 reasoning 事件流上并不完全可靠，但修复是按**单一症状**打补丁，而不是按**完整状态生命周期**补丁。因此一旦上游在另一条路径（`output_item.done`）上出现相同类别的不完整事件，问题再次暴露。

原有处理与工具调用完成通知相邻，但没有 reasoning done 守卫：

```typescript
// 问题代码
// Notify when function_call_arguments are done (tool call complete)
if (
    data &&
    data.type === 'response.function_call_arguments.done' &&
    data.item_id &&
    _onFunctionCallDone
) {
    try {
        _onFunctionCallDone(data.item_id);
    } catch {
```

**修复**：  
在工具调用完成通知之前插入 reasoning done 修复逻辑，从而将补丁扩展到完整事件生命周期中的“收尾事件”。

```typescript
// 修复代码
// 4. Fix Copilot Responses API sending output_item.done for reasoning
// without a preceding output_item.added — inject the missing added event.
if (
    data &&
    data.type === 'response.output_item.done' &&
    data.item &&
    data.item.type === 'reasoning' &&
    data.item.id &&
    !seenReasoningItems.has(data.item.id)
) {
    seenReasoningItems.add(data.item.id);
    const fakeItemAdded = {
        type: 'response.output_item.added',
        item: {
            id: data.item.id,
            type: 'reasoning',
            encrypted_content: '',
        },
    };
    const injectedLine = `data: ${JSON.stringify(fakeItemAdded)}`;
    emitSSEDebug(injectedLine, 'injected');
    controller.enqueue(encoder.encode(injectedLine + '\n'));
}

// Notify when function_call_arguments are done (tool call complete)
if (data && data.type === 'response.function_call_arguments.done' && data.item_id && _onFunctionCallDone) {
    try {
        _onFunctionCallDone(data.item_id);
    } catch {
```

**根因总结**：  
这反映出兼容性修复中常见的模式问题：**按案例修复，而不是按协议状态图修复**。只要没有对事件生命周期进行系统枚举，类似缺陷就会在相邻状态重复出现。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `96ed51af` | fix: use cumulative thread tool calls for skill extraction trigger |
| `d2d080e1` | fix: inject missing output_item.added for reasoning on output_item.done |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **技能提取漏触发** | 高 | 多轮渐进式任务中，即使线程累计已有足够工具调用，自动技能提取仍可能完全不触发 |
| **技能沉淀延迟/缺失** | 高 | 用户完成可复用工作流后未生成技能，影响后续复用效率与产品价值感知 |
| **重复分析或分析节奏异常** | 中 | 消息级去重无法准确表达线程级分析进度，可能造成分析节奏不合理 |
| **流式响应中断** | 高 | Copilot GPT-5.4 返回缺失 reasoning added 的 done 事件时，可能导致 SDK 抛出 TypeError，流式输出中断 |
| **推理内容展示异常** | 中 | reasoning item 无法被正确初始化，导致相关内容丢失或无法正常呈现 |
| **兼容性稳定性下降** | 中 | 与特定上游 Responses API 实现的互操作性不足，放大了供应商行为差异对前台体验的影响 |

## 经验教训

### 1. 触发条件必须与业务语义一致

自动技能提取的目标是识别“线程中是否形成了可复用模式”，因此触发指标必须是线程级、累计性的，而不是当前轮次的瞬时统计。局部指标虽然实现简单，但会在多轮任务场景下系统性失真。

**行动项**: 对所有后台分析、自动提取、记忆沉淀类功能进行一次“指标语义审查”，确认触发维度（轮次/消息/线程/会话）与产品目标一致。

### 2. 去重状态的归属层级必须正确

线程级分析若使用消息级标记去重，必然出现漏触发、重复触发、节奏异常等问题。状态应归属于业务对象本身，或者至少记录足以重建线程级进度的快照。

**行动项**: 建立“状态归属设计规范”，在评审阶段明确每个状态字段的业务归属对象，并在 schema 变更时进行一致性审查。

### 3. 兼容层必须按协议状态机设计，而不是按异常样本打补丁

对流式协议的兼容不能只修出现过的某一个事件类型。只要上游可能缺失 `added`，就必须检查所有依赖该前置状态的后续事件，如 delta、done、completed 等。兼容层应构建“最小完备状态机”。

**行动项**: 为 Responses/SSE 兼容逻辑补充状态图文档和异常事件矩阵测试，覆盖缺失 added、乱序 done、重复 delta 等路径。

### 4. 面向 LLM 的摘要构造需要上下文分层

长线程摘要不能简单线性拼接并整体截断。若不区分早期背景和近期关键步骤，模型对“是否值得抽取技能”的判断会受噪声影响，表现出不稳定和不可解释性。

**行动项**: 将“分层摘要策略”沉淀为通用工具，供技能提取、记忆提取、会话压缩等多个模块复用。

## 预防措施

### 短期
- [ ] 为自动技能提取添加集成测试，覆盖“多轮小步工具调用累计达到阈值后触发”的场景
- [ ] 为 `analyzeAndExtractSkill` 增加日志字段，记录 `totalToolCalls`、`lastAnalyzedToolCallCount`、`newToolCalls`
- [ ] 为 Responses API 兼容层添加单元测试，覆盖 `response.output_item.done` 缺失 `response.output_item.added` 的异常流
- [ ] 在流式 transform 中增加协议异常计数与调试埋点，便于识别上游 API 非标准行为

### 长期
- [ ] 将技能提取分析状态从“消息 metadata 附带线程快照”演进为显式的线程级分析状态模型
- [ ] 为所有流式协议兼容逻辑建立统一的事件状态机框架，而非在各分支中散布补丁
- [ ] 统一抽象长对话摘要策略，建立“近期高权重、历史压缩”的标准化上下文构造组件
- [ ] 在引入新的模型供应商或代理通道时，建立协议一致性回归测试流程

## 相关文档

- `electron/server.ts` - 自动技能提取触发、线程级累计统计、分析去重与广播逻辑
- `electron/skill-extraction.ts` - 技能提取会话摘要构造逻辑
- `electron/database-schema.ts` - 消息元数据 schema，新增 `skillExtractionToolCallCount`
- `electron/network.ts` - Responses API / SSE 流式兼容修复，注入缺失的 reasoning `output_item.added`