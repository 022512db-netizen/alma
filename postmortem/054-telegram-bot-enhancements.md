# Postmortem: Telegram机器人功能完善

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-054 |
| **严重级别** | P2 - 中等 (功能缺失与网络连接问题) |
| **影响范围** | 所有使用代理网络环境的Telegram机器人用户，以及尝试在群组中使用机器人的用户 |
| **发生时间** | 2026-02-11 14:42 ~ 2026-02-11 15:38 |
| **持续时间** | 约 56 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

Telegram机器人模块存在两个关键功能缺陷：

1. **网络代理设置未生效**：机器人在进行API调用时直接使用原生`fetch()`，绕过了应用的代理配置，导致在需要代理访问的网络环境中无法正常工作
2. **群组聊天支持缺失**：机器人无法在Telegram群组中正常工作，缺少@提及检测、回复识别、发送者身份标识等群组聊天必需的功能

这些问题严重限制了机器人的使用场景，特别是在企业网络环境和多人协作场景中。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-11 14:42 | 添加Telegram群组聊天支持 | `b90a5b6` |
| 02-11 15:38 | 修复代理设置未应用到Telegram API请求 | `4a72ff4` |

## 根因分析

### 问题 1: Telegram API请求绕过代理设置

**文件**: `electron/channels/telegram-bot.ts`

**问题**：所有Telegram API调用直接使用原生`fetch()`函数，完全绕过了应用配置的网络代理设置。这导致在企业网络或需要代理访问外部服务的环境中，机器人无法连接到Telegram服务器。

```typescript
// 问题代码
const resp = await fetch(this.apiUrl(method), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined,
});

// 文件下载也直接使用fetch
const resp = await fetch(fileUrl);
```

**修复**：将所有`fetch()`调用替换为应用的`networkFetch()`，确保所有网络请求都遵循统一的代理配置。

```typescript
// 修复代码
import { networkFetch } from '../network';

const resp = await networkFetch(this.apiUrl(method), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined,
});

// 统一使用networkFetch下载文件
const resp = await networkFetch(fileUrl);
```

### 问题 2: 群组聊天功能完全缺失

**文件**: `electron/channels/telegram-bot.ts`

**问题**：机器人缺少群组聊天的核心功能，包括：
- 无法识别群组环境
- 不能检测@提及和回复
- 缺少发送者身份标识
- 没有群组专用的响应策略

```typescript
// 问题代码 - 缺少群组检测和@提及处理
const userId = msg.from.id;
const chatId = msg.chat.id;

// 直接处理所有消息，无群组区分
if (this.allowedUserIds.size > 0 && !this.allowedUserIds.has(String(userId))) {
    this.sendMessage(chatId, '⛔ 你没有使用此机器人的权限').catch(() => {});
    return;
}
```

**修复**：添加完整的群组聊天支持，包括智能响应触发、身份标识和上下文管理。

```typescript
// 修复代码
const chatType = msg.chat.type; // 'private', 'group', 'supergroup', 'channel'
const isGroup = chatType === 'group' || chatType === 'supergroup';

// 群组中只响应@提及、回复或命令
if (isGroup) {
    const text = msg.text || msg.caption || '';
    const botUsername = this.botUsername;
    const isReplyToBot = msg.reply_to_message?.from?.id === this.botId;
    const isMentioned = botUsername && text.toLowerCase().includes(`@${botUsername.toLowerCase()}`);
    const isCommand = text.startsWith('/');

    if (!isReplyToBot && !isMentioned && !isCommand) {
        return; // 不是针对机器人的消息，忽略
    }
}
```

### 问题 3: 缺少机器人身份信息获取

**文件**: `electron/channels/telegram-bot.ts`

**问题**：机器人未获取和存储自身的用户名信息，导致无法正确检测@提及。

```typescript
// 问题代码
private botId: number | null = null;
// 缺少botUsername字段

const me = await this.apiCall('getMe');
if (me.ok && me.result?.id) {
    this.botId = me.result.id; // 只存储ID，未存储用户名
}
```

**修复**：完整获取并存储机器人信息，支持@提及检测。

```typescript
// 修复代码
private botId: number | null = null;
private botUsername: string | null = null;

const me = await this.apiCall('getMe');
if (me.ok && me.result?.id) {
    this.botId = me.result.id;
    this.botUsername = me.result.username || null; // 存储用户名
    console.log(`[TelegramBot] Bot ID: ${this.botId}, username: @${this.botUsername}`);
}
```

### 问题 4: 群组消息缺少发送者标识

**文件**: `electron/channels/message-bridge.ts`

**问题**：在群组聊天中，AI无法识别不同发送者，导致上下文混乱和回复错位。

```typescript
// 问题代码 - 所有消息都被当作同一用户处理
const platformHint = `[System: The user is chatting with you via Telegram (username: @${username || 'unknown'}).`;
```

**修复**：为群组消息添加发送者身份前缀，并提供群组聊天专用的系统提示。

```typescript
// 修复代码
const isGroup = chatId < 0; // Telegram群组ID为负数
const groupHint = isGroup
    ? `\n\nGROUP CHAT RULES: This is a group chat. Multiple people are talking. Each message is prefixed with [From: name (@username)]. Address people by name. Be a good group participant — don't dominate the conversation.`
    : '';

// 添加发送者身份标识
if (isGroup) {
    const senderName = msg.from.first_name || msg.from.username || String(userId);
    const senderTag = msg.from.username ? ` (@${msg.from.username})` : '';
    text = `[From: ${senderName}${senderTag}] ${text}`;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b90a5b6` | 添加完整的Telegram群组聊天支持功能 |
| `4a72ff4` | 修复代理设置未应用到Telegram Bot API请求的问题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **网络连接失败** | 高 | 代理环境用户完全无法使用机器人 |
| **功能缺失** | 高 | 群组聊天场景无法正常工作 |
| **用户体验差** | 中 | 群组中机器人响应所有消息，造成干扰 |
| **上下文混乱** | 中 | AI无法区分群组中的不同发送者 |
| **安全风险** | 低 | 群组权限控制不当 |

## 经验教训

### 1. 网络请求应统一管理

在多模块应用中，不同组件的网络请求必须使用统一的网络层，确保代理、认证、重试等配置的一致性。直接使用原生网络API会绕过应用级别的网络策略。

**行动项**: 审查所有模块，确保使用统一的networkFetch()而非原生fetch()。

### 2. 功能设计需考虑多场景适配

Telegram机器人需要同时支持私聊和群组聊天两种截然不同的使用模式。在设计阶段就应该考虑到这些差异，而不是后期补充。

**行动项**: 建立功能需求检查清单，确保多场景兼容性设计。

### 3. 外部服务集成需要完整的身份信息获取

与外部API集成时，应该获取完整的身份和权限信息，而不是仅获取最小必需信息。这些信息在后续功能扩展中往往是必需的。

**行动项**: 制定外部服务集成规范，要求获取完整的服务信息。

## 预防措施

### 短期

- [ ] 添加网络请求一致性检查的ESLint规则
- [ ] 为Telegram机器人添加群组和私聊场景的集成测试
- [ ] 审查所有外部API集成，确保使用统一网络层

### 长期

- [ ] 建立外部服务集成的标准化框架
- [ ] 实现网络请求的统一拦截和监控机制
- [ ] 添加多场景功能测试的自动化检查

## 架构建议

### 推荐的外部服务集成模式

```
外部服务模块
    │
    ├─ 统一网络层 (networkFetch)
    │       │
    │       ├─ 代理配置
    │       ├─ 认证处理
    │       └─ 错误重试
    │
    ├─ 完整身份信息获取
    │       │
    │       ├─ 用户名/ID
    │       ├─ 权限信息
    │       └─ 功能特性
    │
    └─ 多场景适配层
            │
            ├─ 私聊处理逻辑
            ├─ 群组处理逻辑
            └─ 通用功能抽象
```

## 相关文档

- `electron/channels/telegram-bot.ts` - Telegram机器人核心逻辑
- `electron/channels/message-bridge.ts` - 消息桥接和上下文处理
- `electron/network.ts` - 统一网络请求层