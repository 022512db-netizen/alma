# Postmortem: 群聊功能优化

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-063 |
| **严重级别** | P1 - 高 (群聊功能缺陷) |
| **影响范围** | 所有使用 Telegram 群聊的用户 |
| **发生时间** | 2026-02-11 |
| **持续时间** | 约 19 分钟 |
| **修复 Commits** | 5 个 |

## 事故描述

群聊功能存在多个关键缺陷，严重影响了 AI 助手 Alma 在 Telegram 群聊中的表现：

1. **消息检测失败**：AI 无法正确识别用户通过名称提及（"alma"）的消息，只能识别 @username 格式的提及
2. **人员身份混淆**：缺乏明确的人员区分逻辑，导致 AI 混淆不同用户的身份和消息
3. **上下文隔离问题**：每个用户使用独立的对话线程，导致 AI 无法看到完整的群聊上下文
4. **性能配置不当**：输出 token 限制过低（5 tokens），无法满足 AI 模型的最低要求
5. **内存占用过高**：加载完整的人员档案内容到上下文中，造成不必要的内存和 token 消耗

这些问题导致群聊功能基本不可用，严重影响用户体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-11 18:24 | 修复名称提及检测 | `5032538` |
| 02-11 18:27 | 修复输出 token 限制 | `6d43ff9` |
| 02-11 18:32 | 统一群聊对话线程 | `7718934` |
| 02-11 18:34 | 强化人员身份区分 | `ad0ef59` |
| 02-11 18:43 | 优化人员档案加载 | `cbf7e46` |

## 根因分析

### 问题 1: 名称提及检测不完整

**文件**: `electron/channels/telegram-bot.ts`

**问题**：系统只检测 @username 格式的提及，忽略了用户直接使用 "alma" 名称的情况，导致大量有效消息被忽略。

```typescript
// 问题代码
const isMentioned = botUsername && text.toLowerCase().includes(`@${botUsername.toLowerCase()}`);
// ...
if (!isReplyToBot && !isMentioned && !isCommand) {
    // 使用 AI 检测是否针对机器人
}
```

**修复**：添加对 "alma" 名称的检测，确保所有提及方式都能被识别。

```typescript
// 修复代码
const isMentioned = botUsername && text.toLowerCase().includes(`@${botUsername.toLowerCase()}`);
const isNameMentioned = text.toLowerCase().includes('alma');
// ...
if (!isReplyToBot && !isMentioned && !isNameMentioned && !isCommand) {
    // 使用 AI 检测是否针对机器人
}
```

### 问题 2: AI 检测功能配置不当

**文件**: `electron/channels/telegram-bot.ts`

**问题**：输出 token 限制设置为 5，低于大多数 AI 模型的最低要求，可能导致响应被截断或生成失败。

```typescript
// 问题代码
maxOutputTokens: 5,
```

**修复**：将限制提高到 16，满足模型的最低要求。

```typescript
// 修复代码
maxOutputTokens: 16,
```

### 问题 3: 群聊上下文隔离

**文件**: `electron/channels/message-bridge.ts`

**问题**：每个用户使用独立的对话线程，导致 AI 无法看到完整的群聊上下文，无法理解对话的连贯性。

```typescript
// 问题代码
let { threadId, isNew } = await channelMappingService.getOrCreateMapping('telegram', String(chatId), String(userId), defaultModel);
```

**修复**：群聊使用统一的 'group' 作为用户标识，确保所有成员共享一个对话线程。

```typescript
// 修复代码
const isGroupChat = chatId < 0;
const mappingUserId = isGroupChat ? 'group' : String(userId);
let { threadId, isNew } = await channelMappingService.getOrCreateMapping('telegram', String(chatId), mappingUserId, defaultModel);
```

### 问题 4: 人员身份区分逻辑缺失

**文件**: `electron/channels/message-bridge.ts`

**问题**：群聊提示信息过于简单，缺乏明确的身份区分指导，容易导致 AI 混淆不同用户。

```typescript
// 问题代码（原有提示过于简化）
`\n\nGROUP CHAT RULES: This is a group chat. Multiple people are talking. Each message is prefixed with [From: name (@username)]. Address people by name. Be a good group participant — don't dominate the conversation.`
```

**修复**：重写群聊规则，强调身份区分的重要性，提供详细的操作指导。

```typescript
// 修复代码
`\n\nGROUP CHAT RULES: This is a group chat. Multiple people are talking. Each message is prefixed with [From: name (@username)]. You MUST pay close attention to WHO is saying WHAT. Never confuse one person with another.

CRITICAL — DISTINGUISH PEOPLE:
- Read the [From: ...] prefix on EVERY message carefully
- Remember who asked what — when replying, address the correct person by name
- Different people have different personalities, languages, and interests — track them separately`
```

### 问题 5: 人员档案加载效率低下

**文件**: `electron/channels/message-bridge.ts`

**问题**：直接加载完整的人员档案内容到上下文中，造成 token 浪费和内存占用过高。

```typescript
// 问题代码
const content = fs.readFileSync(path.join(profileDir, f), 'utf-8').trim();
if (content) profiles.push(`### ${name}\n${content}`);
// ...
peopleContext = `\n\nKNOWN PEOPLE:\n${profiles.join('\n\n')}`;
```

**修复**：只加载档案摘要信息，提供获取完整档案的指导。

```typescript
// 修复代码
const content = fs.readFileSync(path.join(profileDir, f), 'utf-8').trim();
if (content) {
    // 提取首行作为摘要，显示行数
    const firstLine = content.split('\n')[0].substring(0, 80);
    const lineCount = content.split('\n').filter((l: string) => l.trim()).length;
    summaries.push(`- ${name}: ${firstLine} (${lineCount} lines — use \`alma people show ${name}\` for full profile)`);
}
// ...
peopleContext = `\n\nKNOWN PEOPLE (summaries — run \`alma people show <name>\` to see full profile before responding to someone):\n${summaries.join('\n')}`;
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `5032538` | 添加对 "alma" 名称提及的检测支持 |
| `6d43ff9` | 将输出 token 限制从 5 提高到 16 |
| `7718934` | 群聊使用共享对话线程以保持上下文连贯性 |
| `ad0ef59` | 强化群聊提示以防止人员身份混淆 |
| `cbf7e46` | 优化人员档案加载为懒加载模式 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能不可用** | 严重 | 用户通过名称提及无法激活 AI |
| **上下文丢失** | 高 | AI 无法理解群聊的完整对话流程 |
| **身份混淆** | 高 | AI 可能将一个人的话归因给另一个人 |
| **响应不稳定** | 中 | 低 token 限制可能导致检测失败 |
| **性能问题** | 低 | 不必要的内存和 token 消耗 |

## 经验教训

### 1. 用户交互模式需要全面考虑

群聊环境中用户的交互方式多样化，不能仅考虑标准的 @mention 格式。需要分析用户的自然使用习惯，支持多种提及方式。

**行动项**: 建立用户交互模式的完整测试用例，覆盖所有可能的提及方式。

### 2. 上下文共享策略至关重要

多用户环境下的上下文管理需要平衡隔离性和连贯性。群聊场景下，连贯性往往比隔离性更重要。

**行动项**: 为不同的多用户场景制定明确的上下文管理策略指南。

### 3. AI 模型配置需要遵循最佳实践

配置参数应该基于模型的技术要求，而不是主观估计。过低的 token 限制会影响模型的正常工作。

**行动项**: 建立 AI 模型配置参数的验证机制，确保所有配置都符合模型要求。

### 4. 懒加载是处理大量数据的有效策略

在可能存在大量用户档案的场景下，预加载所有数据会造成不必要的资源消耗。懒加载可以在保持功能完整的同时优化性能。

**行动项**: 审查所有数据加载逻辑，识别可以应用懒加载的场景。

## 预防措施

### 短期

- [ ] 添加群聊功能的端到端测试，覆盖所有提及方式
- [ ] 建立 AI 模型配置参数的验证检查
- [ ] 为多用户场景创建专门的测试环境

### 长期

- [ ] 设计统一的多用户上下文管理框架
- [ ] 实现智能的数据加载策略，根据使用情况动态调整
- [ ] 建立用户交互模式的自动识别和适配机制

## 相关文档

- `electron/channels/telegram-bot.ts` - Telegram 机器人核心逻辑
- `electron/channels/message-bridge.ts` - 消息桥接和上下文管理
- `package-lock.json` - 版本更新记录