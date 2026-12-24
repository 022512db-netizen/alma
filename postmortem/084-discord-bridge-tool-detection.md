# Postmortem: Discord桥接工具检测机制缺陷

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-084 |
| **严重级别** | P2 - 高 (功能缺陷，影响用户体验) |
| **影响范围** | 所有使用 Discord 桥接功能且 AI 承诺跨频道发送消息的用户 |
| **发生时间** | 2026-02-23 16:14 ~ 2026-02-23 17:48 |
| **持续时间** | 约 1.5 小时 |
| **修复 Commits** | 2 个 |

## 事故描述

Discord 桥接系统中的承诺检测机制存在严重缺陷，当 AI 承诺向其他频道发送消息但实际只执行了轻量级工具调用（如反应表情符号、技能加载等）时，系统错误地认为承诺已经履行，不会触发后续的执行提示。这导致用户在私信中被告知"我会告诉他"，但实际上消息从未发送到目标频道。

具体表现为：
1. **虚假承诺履行**：AI 说会发送消息到其他频道，但只是发送了表情反应
2. **承诺检测绕过**：轻量级工具调用被错误地视为实质性操作
3. **硬编码匹配局限**：只检查特定的 `alma discord send` 命令模式

这是一个影响用户信任度的功能性问题，用户期望的跨频道消息传递没有实际发生。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-23 16:14 | **初始修复**：识别轻量级工具调用问题 | `6a7c9c71` |
| 02-23 17:48 | **完善修复**：通用轻量级工具检测机制 | `f75d8674` |

## 根因分析

### 问题 1: 轻量级工具调用绕过承诺检测

**文件**: `electron/channels/discord-bridge.ts`

**问题**：原始逻辑简单地检查 `gen.hadToolCalls` 标志来决定是否跳过承诺检测。当 AI 只执行轻量级操作（如发送表情反应、技能加载）时，系统错误地认为承诺已经履行。

```typescript
// 问题代码
if (!gen.hadToolCalls && !gen.isCommitmentFollowup && responseText.length > 0) {
    hasCommitment = await this.detectCommitment(responseText);
    if (hasCommitment) {
        debugLog('[DiscordBridge] Commitment detected without tool calls, will inject follow-up. Text:', responseText.substring(0, 80));
    }
}
```

**修复**：引入实质性发送操作检测，只有真正的跨频道发送命令才会跳过承诺检测。

```typescript
// 修复代码
if (!gen.isCommitmentFollowup && responseText.length > 0) {
    // Check if AI used a "substantive" tool that actually sends messages elsewhere
    let hadSubstantiveSend = false;
    if (gen.hadToolCalls) {
        try {
            const msgs = databaseService.getMessagesByThreadId(data.threadId);
            const lastAsst = [...msgs].reverse().find((m: any) => {
                const msg = typeof m.message === 'string' ? JSON.parse(m.message) : m.message;
                return msg.role === 'assistant';
            });
            if (lastAsst) {
                const msg = typeof lastAsst.message === 'string' ? JSON.parse(lastAsst.message) : lastAsst.message;
                const toolParts = (msg.parts || []).filter((p: any) => (p.type || '').startsWith('tool-'));
                hadSubstantiveSend = toolParts.some((tp: any) => {
                    const cmd = tp.input?.command || '';
                    return /alma\s+(discord\s+send|discord\s+dm|group\s+send|dm)\s/.test(cmd);
                });
            }
        } catch {
            /* ignore */
        }
    }
    if (!hadSubstantiveSend) {
        hasCommitment = await this.detectCommitment(responseText);
    }
}
```

### 问题 2: 硬编码命令匹配的局限性

**文件**: `electron/channels/discord-bridge.ts`

**问题**：第一次修复使用硬编码的正则表达式来检测特定的 `alma discord send` 命令，这种方法不够通用且容易遗漏其他类型的实质性工具调用。

```typescript
// 问题代码
hadSubstantiveSend = toolParts.some((tp: any) => {
    const cmd = tp.input?.command || '';
    return /alma\s+(discord\s+send|discord\s+dm|group\s+send|dm)\s/.test(cmd);
});
```

**修复**：采用通用的轻量级工具白名单机制，更加灵活和可维护。

```typescript
// 修复代码
const LIGHTWEIGHT_TOOLS = new Set(['tool-Skill', 'tool-ToolSearch', 'tool-Reactions', 'tool-reactions']);
hadSubstantiveToolCall = toolParts.some((tp: any) => {
    const toolType = tp.type || '';
    // Skip step-start and lightweight tools
    if (toolType === 'step-start' || LIGHTWEIGHT_TOOLS.has(toolType)) return false;
    // Also check if it's a Bash call that only runs reactions/curl to reaction API
    if (toolType === 'tool-Bash') {
        const cmd = tp.input?.command || '';
        if (/\/api\/discord\/reaction|\/api\/reaction\/set/.test(cmd)) return false;
    }
    return true;
});
```

### 问题 3: 承诺跟进提示不够明确

**文件**: `electron/channels/discord-bridge.ts`

**问题**：原始的跟进提示过于通用，没有明确指出需要使用特定的跨频道发送命令。

```typescript
// 问题代码
text: '[System: You just promised to do something in your last message. Execute it NOW using your tools. Do not reply with more text about what you will do — just do it. After completing, send a brief confirmation of what you did.]',
```

**修复**：提供更具体和强制性的指导，明确要求使用 `alma discord send` 命令。

```typescript
// 修复代码
text: '[System: You just promised to do something in your last message but did NOT actually execute it. You MUST execute it NOW using tools. CRITICAL: If you promised to tell/message someone in another channel, use `alma discord send <channelId> "message"` via Bash — your text reply here does NOT reach other channels. Do NOT just type the message. Execute the command. After completing, send a brief confirmation.]',
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `6a7c9c71` | **核心修复**：识别轻量级工具调用问题，实现实质性发送检测 |
| `f75d8674` | **改进修复**：从硬编码匹配改为通用轻量级工具检测机制 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **承诺未履行** | 高 | AI 承诺发送消息到其他频道但实际未执行 |
| **用户困惑** | 中 | 用户在私信中被告知消息会发送，但目标用户未收到 |
| **信任度下降** | 中 | 用户对 AI 履行承诺的能力产生质疑 |
| **功能不可靠** | 中 | 跨频道消息传递功能表现不一致 |

## 经验教训

### 1. 避免过度简化的布尔标志检查

简单的 `hadToolCalls` 标志无法区分工具调用的性质和重要性。不同类型的工具调用对业务逻辑的影响差异很大，需要进行细粒度的分类。

**行动项**: 建立工具调用分类体系，区分轻量级和实质性操作。

### 2. 使用白名单而非黑名单进行分类

硬编码特定命令模式的检测容易遗漏边缘情况，且不易维护。使用轻量级工具白名单的方式更加灵活和可扩展。

**行动项**: 为所有工具类型建立明确的分类标准和配置化管理。

### 3. 系统提示需要足够具体和可执行

通用的系统提示往往无法引导 AI 执行正确的操作。特别是在跨系统交互的场景下，需要明确指出具体的命令和参数格式。

**行动项**: 审查所有系统提示，确保包含具体的操作指导和命令示例。

## 复现步骤

1. 在 Discord DM 中向 AI 请求转发消息到某个群组频道
2. AI 回应"我会告诉他们"并发送一个表情反应（👌）
3. 观察目标频道：没有收到预期的消息
4. 检查数据库：只有轻量级工具调用记录，没有实际的发送命令

## 预防措施

### 短期

- [ ] 添加工具调用分类的单元测试
- [ ] 为轻量级工具白名单建立配置文件
- [ ] 增加承诺检测的调试日志

### 长期

- [ ] 设计统一的工具调用分类和权重系统
- [ ] 实现承诺履行状态的持久化跟踪
- [ ] 建立跨频道操作的端到端测试框架
- [ ] 考虑实现承诺-执行的事务性保证

## 架构建议

### 推荐的工具分类模式

```
工具调用
    │
    ├─ 轻量级工具
    │       │
    │       ├─ 技能加载 (tool-Skill)
    │       ├─ 工具搜索 (tool-ToolSearch)  
    │       ├─ 表情反应 (tool-Reactions)
    │       └─ API 状态查询
    │
    └─ 实质性工具
            │
            ├─ 跨频道消息发送
            ├─ 文件操作
            └─ 外部系统调用
```

## 相关文档

- `electron/channels/discord-bridge.ts` - Discord 桥接核心逻辑和承诺检测机制