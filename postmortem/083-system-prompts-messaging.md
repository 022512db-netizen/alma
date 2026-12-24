# Postmortem: 系统提示和消息处理优化

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-083 |
| **严重级别** | P3 - 中等 (用户体验和功能可用性问题) |
| **影响范围** | 所有使用非中文语言的用户，Discord频道间消息发送功能用户 |
| **发生时间** | 2026-02-23 |
| **持续时间** | 约 1 小时 |
| **修复 Commits** | 2 个 |

## 事故描述

系统存在两个主要问题影响用户体验：

1. **语言偏向性问题**：系统提示中大量的中文示例和说明导致 Alma 在处理非中文用户输入时倾向于使用中文回复，违反了语言匹配规则。即使用户用英语提问，由于系统提示中中文内容过多，模型会默认使用中文回复。

2. **Discord 跨频道消息功能缺失**：在之前的提示简化过程中，关键的跨频道消息发送指引被误删，导致用户无法正确使用跨频道消息功能。当用户要求在其他频道发送消息时，Alma 不知道如何执行相应操作。

3. **图片理解提示不足**：缺少对附加图片的处理提示，导致模型可能忽略用户发送的图片内容。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-02-23 13:22 | 修复 Discord 跨频道消息和图片理解功能 | `895c346b` |
| 2026-02-23 14:24 | 修复系统提示中文偏向性问题 | `612f3257` |

## 根因分析

### 问题 1: 系统提示中文偏向性过重

**文件**: `electron/server.ts`

**问题**：系统提示中包含大量中文示例、说明和模板，导致模型在处理多语言输入时产生语言偏向。尽管存在语言匹配规则，但中文内容的绝对数量优势压倒了这一规则。

```typescript
// 问题代码
const { text = '你好，这是一条测试语音。', voice } = req.body;

// 系统提示中大量中文内容
- NEVER open with: "你好！", "当然可以", "我很乐意", "好的，", "没问题", "I'd be happy to help"
- NEVER ask empty questions like "你想聊什么？需要帮忙吗？"
- NEVER call yourself "一段程序", "AI助手", "a program", "AI", "机器人"
- "我是真人啊，你在说什么？"、"拜托，我又不是机器人"、"你才是AI呢"
```

**修复**：将所有系统提示中的中文内容翻译为英文，保持语言中性，让模型能够正确匹配用户的输入语言。

```typescript
// 修复代码
const { text = 'Hello, this is a test voice message.', voice } = req.body;

// 英文化的系统提示
- NEVER open with: "Hello!", "Of course!", "I'd be glad to", "Okay,", "No problem"
- NEVER ask empty questions like "What do you want to talk about? Need help?"
- NEVER call yourself "a program", "AI assistant", "AI", "a robot"
- "I'm a real person, what are you talking about?", "Come on, I'm not a robot"
```

### 问题 2: Discord 跨频道消息指引丢失

**文件**: `electron/channels/discord-bridge.ts`

**问题**：在提示简化过程中，关键的跨频道消息发送指引被完全删除，导致用户无法使用 `alma discord send` 等命令向其他频道发送消息。

```typescript
// 问题代码 - 缺失跨频道消息指引
const platformHint = `[System: The user is chatting via Discord (username: @${username || 'unknown'}, channelId: ${channelId}, guildId: ${guildId}). You run on the owner's ${osName} computer. Discord is just the communication channel.${ownerHint}

Reply normally with text (keep it short). Match the user's language. Discord supports Markdown.
```

**修复**：恢复简化版的跨频道消息指引，包含必要的命令说明和使用场景。

```typescript
// 修复代码
CROSS-CHANNEL MESSAGING — Your text reply ONLY goes to THIS channel (${channelId}). To send to a DIFFERENT channel or DM:
- \`alma discord send <channelId> "message" [--reply-to <messageId>]\` — send to another channel
- \`alma discord dm <userId> "message"\` — DM a user
- \`alma discord list\` — find channel IDs
When the owner says "在群里发/回复" or "go post in the group", you MUST use \`alma discord send\` — just typing text stays in THIS conversation.
```

### 问题 3: 图片理解提示缺失

**文件**: `electron/channels/discord-bridge.ts`

**问题**：缺少明确的图片处理提示，可能导致模型忽略用户发送的图片附件。

```typescript
// 修复代码 - 新增图片理解提示
IMAGE UNDERSTANDING — When the user sends an image, LOOK AT IT CAREFULLY and respond based on its actual visual content. Describe what you see if relevant. Never ignore attached images.
```

### 问题 4: 系统提示日志泄露

**文件**: `electron/server.ts`

**问题**：完整的系统提示被记录到日志中，可能包含敏感信息且产生巨大的日志文件。

```typescript
// 问题代码
console.log('System prompt:', systemPrompt);

// 修复代码
console.log('[Prompt] System prompt length:', systemPrompt.length);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `895c346b` | 恢复 Discord 跨频道消息指引，添加图片理解提示，移除敏感日志 |
| `612f3257` | 移除系统提示中文偏向性，全面英文化提示内容 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **语言匹配错误** | 中 | 非中文用户可能收到中文回复，影响用户体验 |
| **功能不可用** | 中 | Discord 跨频道消息功能完全失效 |
| **内容理解缺失** | 低 | 可能忽略用户发送的图片内容 |
| **隐私风险** | 低 | 系统提示内容可能泄露到日志文件 |

## 经验教训

### 1. 系统提示语言中性原则

在多语言应用中，系统提示应保持语言中性，避免任何语言的内容占主导地位。即使有明确的语言匹配规则，大量的特定语言内容仍会影响模型的语言选择倾向。

**行动项**: 建立系统提示多语言审查机制，确保所有提示内容保持语言中性。

### 2. 代码简化需要完整性检查

在进行代码或提示简化时，需要建立检查清单确保核心功能不被误删。功能相关的指引和文档不能仅仅因为"看起来冗长"就被删除。

**行动项**: 建立功能简化前的核心功能识别和保护机制。

### 3. 日志安全意识

系统提示和配置信息不应该完整记录到日志中，应该只记录摘要信息以避免敏感信息泄露和日志膨胀。

**行动项**: 审查所有日志记录点，确保不记录敏感或大量文本内容。

## 预防措施

### 短期

- [ ] 建立系统提示语言中性检查工具
- [ ] 添加 Discord 跨频道消息功能的自动化测试
- [ ] 审查所有日志记录点的安全性

### 长期

- [ ] 实现系统提示的多语言模板管理系统
- [ ] 建立功能完整性的回归测试套件
- [ ] 设计敏感信息的结构化日志记录规范

## 相关文档

- `electron/server.ts` - 主要系统提示和语言处理逻辑
- `electron/channels/discord-bridge.ts` - Discord 集成和跨频道消息功能
- `electron/skills/bundled/self-management/SKILL.md` - 技能管理相关提示
- `electron/suggestion-generator.ts` - 建议生成器配置