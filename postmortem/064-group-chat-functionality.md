# Postmortem: 群聊功能优化与修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-064 |
| **严重级别** | P1 - 高 (影响核心功能) |
| **影响范围** | 所有使用 Telegram 群聊功能的用户 |
| **发生时间** | 2026-02-11 |
| **持续时间** | 约 35 分钟 |
| **修复 Commits** | 6 个 |

## 事故描述

Telegram 群聊功能存在多个严重问题，导致 AI 无法正确处理群聊场景：

1. **身份混淆问题**：AI 经常混淆不同用户的身份和发言内容，将一个人的话归属给另一个人
2. **上下文丢失**：群聊中每个用户使用独立线程，导致 AI 无法看到完整对话上下文
3. **响应触发失效**：群聊中 AI 无法正确识别何时应该响应，错过提及 "alma" 名称的消息
4. **性能问题**：完整的用户档案内容被注入上下文，导致 token 消耗过大
5. **检测机制缺陷**：群聊消息检测使用的 token 预算不足，影响判断准确性
6. **历史记录缺失**：群聊消息未被持久化保存，影响长期上下文理解

这些问题严重影响了用户在群聊中与 AI 的交互体验，导致 AI 回复不准确、遗漏重要消息。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-02-11 18:24 | 修复名称提及检测 | `6b61687` |
| 2026-02-11 18:27 | 增加群聊检测 token 预算 | `15f4e26` |
| 2026-02-11 18:32 | 统一群聊线程共享 | `b03fed7` |
| 2026-02-11 18:34 | 强化用户身份区分提示词 | `966e26f` |
| 2026-02-11 18:43 | 优化用户档案懒加载 | `1f75ffd` |
| 2026-02-11 18:58 | 添加群聊历史持久化功能 | `764fd69` |

## 根因分析

### 问题 1: 群聊消息检测机制不完整

**文件**: `electron/channels/telegram-bot.ts`

**问题**：群聊中 AI 仅检测 @username 提及，忽略了直接使用 "alma" 名称的情况，导致用户通过名称呼叫 AI 时无响应。

```typescript
// 问题代码
const isMentioned = botUsername && text.toLowerCase().includes(`@${botUsername.toLowerCase()}`);
if (!isReplyToBot && !isMentioned && !isCommand) {
    // 使用 AI 检测是否针对机器人
}
```

**修复**：添加了对 "alma" 名称的直接检测。

```typescript
// 修复代码
const isMentioned = botUsername && text.toLowerCase().includes(`@${botUsername.toLowerCase()}`);
const isNameMentioned = text.toLowerCase().includes('alma');
if (!isReplyToBot && !isMentioned && !isNameMentioned && !isCommand) {
    // 使用 AI 检测是否针对机器人
}
```

### 问题 2: 群聊检测 token 预算不足

**文件**: `electron/channels/telegram-bot.ts`

**问题**：用于群聊消息检测的 `maxOutputTokens` 设置为 5，低于某些 AI 提供商的最低要求，导致检测失败。

```typescript
// 问题代码
maxOutputTokens: 5,
```

**修复**：提升到 16 个 token，满足提供商最低要求。

```typescript
// 修复代码
maxOutputTokens: 16,
```

### 问题 3: 群聊用户使用独立线程导致上下文分割

**文件**: `electron/channels/message-bridge.ts`

**问题**：群聊中每个用户使用独立的 userId 创建映射，导致 AI 无法看到完整的群聊上下文。

```typescript
// 问题代码
let { threadId, isNew } = await channelMappingService.getOrCreateMapping('telegram', String(chatId), String(userId), defaultModel);
```

**修复**：群聊使用统一的 'group' userId，让所有成员共享一个线程。

```typescript
// 修复代码
const isGroupChat = chatId < 0;
const mappingUserId = isGroupChat ? 'group' : String(userId);
let { threadId, isNew } = await channelMappingService.getOrCreateMapping('telegram', String(chatId), mappingUserId, defaultModel);
```

### 问题 4: 身份区分提示词不够明确

**文件**: `electron/channels/message-bridge.ts`

**问题**：群聊提示词对用户身份区分的强调不够，导致 AI 经常混淆不同用户的发言。

```typescript
// 问题代码（旧提示词）
`\n\nGROUP CHAT RULES: This is a group chat. Multiple people are talking. Each message is prefixed with [From: name (@username)]. Address people by name. Be a good group participant — don't dominate the conversation. Only respond when directly addressed or when you can add genuine value. Keep responses shorter than in private chats.

PERSONALIZATION: Each person has their own conversation thread and memory...`
```

**修复**：重写提示词，增加 "CRITICAL — DISTINGUISH PEOPLE" 部分，明确要求 AI 区分用户身份。

```typescript
// 修复代码
`\n\nGROUP CHAT RULES: This is a group chat. Multiple people are talking. Each message is prefixed with [From: name (@username)]. You MUST pay close attention to WHO is saying WHAT. Never confuse one person with another. Never attribute one person's words, preferences, or questions to someone else.

CRITICAL — DISTINGUISH PEOPLE:
- Read the [From: ...] prefix on EVERY message carefully
- Remember who asked what — when replying, address the correct person by name
- Different people have different personalities, languages, and interests — track them separately
- If Pipi asked a question and yetone comments, don't mix up who asked the original question
- When in doubt about who said what, look back at the [From: ...] prefixes`
```

### 问题 5: 用户档案全量注入导致 token 浪费

**文件**: `electron/channels/message-bridge.ts`

**问题**：将完整的用户档案内容注入群聊上下文，导致 token 消耗过大。

```typescript
// 问题代码
const name = f.replace('.md', '');
const content = fs.readFileSync(path.join(profileDir, f), 'utf-8').trim();
if (content) profiles.push(`### ${name}\n${content}`);
if (profiles.length > 0) {
    peopleContext = `\n\nKNOWN PEOPLE:\n${profiles.join('\n\n')}`;
}
```

**修复**：实现懒加载机制，仅注入档案摘要和行数统计。

```typescript
// 修复代码
const name = f.replace('.md', '');
const content = fs.readFileSync(path.join(profileDir, f), 'utf-8').trim();
if (content) {
    // 提取首行作为摘要，显示行数
    const firstLine = content.split('\n')[0].substring(0, 80);
    const lineCount = content.split('\n').filter((l: string) => l.trim()).length;
    summaries.push(`- ${name}: ${firstLine} (${lineCount} lines — use \`alma people show ${name}\` for full profile)`);
}
if (summaries.length > 0) {
    peopleContext = `\n\nKNOWN PEOPLE (summaries — run \`alma people show <name>\` to see full profile before responding to someone):\n${summaries.join('\n')}`;
}
```

### 问题 6: 缺乏群聊历史持久化机制

**文件**: `bin/alma`, `electron/channels/telegram-bot.ts`, `electron/skills/bundled/memory-management/SKILL.md`

**问题**：群聊消息未被持久化保存，AI 无法访问历史对话进行长期上下文分析。

**修复**：实现完整的群聊历史日志系统和 CLI 查询工具。

```bash
# 新增功能
- 群聊消息日志保存到 ~/.config/alma/groups/<chatId>_<date>.log
- alma group list/history/search CLI 命令
- 智能 token 预算检测（约500 token 而非固定6条消息）
- memory-management 技能更新，包含群聊命令
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `6b61687` | 修复名称提及检测：支持 "alma" 直接提及 |
| `15f4e26` | 提升群聊检测 token 预算到提供商最低要求 |
| `b03fed7` | 统一群聊线程：所有成员共享上下文 |
| `966e26f` | 强化身份区分提示词：防止用户混淆 |
| `1f75ffd` | 实现用户档案懒加载：减少 token 消耗 |
| `764fd69` | **核心修复**：群聊历史持久化与智能预算 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **身份混淆** | 严重 | AI 将用户A的话归属给用户B，造成理解错误 |
| **消息遗漏** | 高 | 直接呼叫 "alma" 的消息被忽略 |
| **上下文缺失** | 高 | AI 无法看到完整群聊历史，回复不准确 |
| **性能问题** | 中 | 完整用户档案导致 token 消耗过大 |
| **功能失效** | 中 | 部分 AI 提供商因 token 限制导致群聊检测失败 |
| **数据丢失** | 低 | 群聊历史未保存，影响长期记忆 |

## 经验教训

### 1. 多用户场景需要明确的身份管理策略

群聊是典型的多用户并发场景，需要在系统设计之初就考虑用户身份区分和上下文共享机制。简单的用户隔离可能导致信息孤岛，而完全共享又可能造成身份混淆。

**行动项**: 建立多用户场景的设计规范，明确何时共享上下文、何时隔离用户。

### 2. AI 提示词需要针对复杂场景进行专门优化

标准的 AI 提示词在群聊等复杂场景下可能不够用，需要添加明确的行为指导和错误预防机制。特别是涉及身份区分的场景，必须在提示词中明确强调。

**行动项**: 为不同使用场景建立专门的提示词模板库。

### 3. 资源消耗优化应采用懒加载模式

将大量数据直接注入 AI 上下文是低效的，应该采用"摘要+按需加载"的模式。AI 先看到数据概览，需要详细信息时再主动获取。

**行动项**: 审查所有上下文注入点，评估懒加载改造的可行性。

### 4. 外部服务限制需要在本地进行适配

不同 AI 提供商的 token 限制不同，系统应该适配最严格的限制，或者根据提供商动态调整参数。

**行动项**: 建立提供商能力检测机制，动态调整请求参数。

## 预防措施

### 短期

- [ ] 添加群聊场景的自动化测试，覆盖多用户交互
- [ ] 建立 token 消耗监控，及时发现上下文膨胀问题
- [ ] 为所有多用户场景添加身份验证检查

### 长期

- [ ] 重构用户身份管理系统，支持更复杂的权限和上下文模型
- [ ] 实现智能上下文管理，根据对话复杂度动态调整信息注入策略
- [ ] 建立跨平台的群聊功能标准化框架

## 相关文档

- `electron/channels/telegram-bot.ts` - Telegram 机器人核心逻辑
- `electron/channels/message-bridge.ts` - 消息桥接和上下文管理
- `bin/alma` - CLI 工具和群聊查询功能
- `electron/skills/bundled/memory-management/SKILL.md` - 记忆管理技能文档