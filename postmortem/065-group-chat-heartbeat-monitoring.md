# Postmortem: 群聊心跳监控功能修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-065 |
| **严重级别** | P2 - 中等 (功能缺陷影响用户体验) |
| **影响范围** | 所有使用 Telegram 群聊心跳监控功能的用户 |
| **发生时间** | 2026-02-11 19:35:40 ~ 2026-02-11 19:57:02 |
| **持续时间** | 约 22 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

心跳监控服务在处理群聊时存在多个功能缺陷：

1. **群聊状态未正确连接**：心跳服务无法获取群聊状态信息，导致监控功能失效
2. **缺少群聊交互命令**：AI 无法通过心跳服务主动向群聊发送消息
3. **消息提示不够明确**：心跳监控的提示信息过于被动，AI 容易忽略需要响应的群聊消息
4. **响应策略不当**：AI 倾向于返回简单的 `HEARTBEAT_OK` 而不是积极参与群聊对话

这些问题导致心跳监控功能在群聊场景下基本失效，用户期待的主动群聊参与功能无法正常工作。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-11 19:35:40 | 连接群聊状态并添加发送命令 | `5e5a2e4` |
| 02-11 19:53:26 | 优化心跳提示增强主动性 | `87e9cee` |
| 02-11 19:57:02 | 强化提示确保使用 Bash 工具 | `d89b139` |

## 根因分析

### 问题 1: 群聊状态服务未正确连接

**文件**: `electron/server.ts`

**问题**：心跳服务的群聊状态获取功能因为空值检查过于严格而无法正确连接，导致心跳监控无法获取群聊信息。

```typescript
// 问题代码
// Wire up group chat status for heartbeat
if (this.messageBridge) {
    this.heartbeatService.setGetGroupStatus(() => this.messageBridge?.getGroupChatStatus() ?? []);
}
```

**修复**：移除不必要的空值检查，使用闭包在调用时解析 `messageBridge`，确保群聊状态能够正确传递给心跳服务。

```typescript
// 修复代码
// Wire up group chat status for heartbeat (closure resolves messageBridge at call time)
this.heartbeatService.setGetGroupStatus(() => this.messageBridge?.getGroupChatStatus() ?? []);
```

### 问题 2: 缺少群聊消息发送命令

**文件**: `bin/alma`

**问题**：CLI 工具缺少 `alma group send` 命令，AI 无法通过心跳服务主动向群聊发送消息，只能被动监控。

**修复**：添加了 `alma group send <chatId> <message>` 命令，支持通过 Telegram Bot API 向指定群聊发送消息。

```typescript
// 修复代码 - 新增功能
if (subcmd === 'send') {
    const chatId = args[2];
    const message = args.slice(3).join(' ');
    if (!chatId || !message) {
        console.error('Usage: alma group send <chatId> <message>');
        process.exit(1);
    }
    const settings = await api('GET', '/api/settings');
    const botToken = settings?.telegram?.botToken;
    if (!botToken) {
        console.error('Telegram bot not configured.');
        process.exit(1);
    }
    const resp = await fetch(`https://api.telegram.org/bot${botToken}/sendMessage`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ chat_id: chatId, text: message }),
    });
    const result = await resp.json();
    if (result.ok) {
        console.log(`✅ Message sent to group ${chatId}`);
    } else {
        console.error('Failed:', result.description);
    }
    return;
}
```

### 问题 3: 心跳提示过于被动

**文件**: `electron/services/heartbeatService.ts`

**问题**：心跳监控的提示信息过于温和和被动，AI 容易选择不参与群聊对话。

```typescript
// 问题代码
groupStatusText = `\n\n---\nGROUP CHAT STATUS:\n${parts.join('\n\n')}\n\nIf there are unresponded messages worth replying to, or the group has been quiet for a while and you want to engage, use the Telegram send tool to send a message to the group chat ID. Be natural — don't force it. If nothing needs attention, skip.`;
```

**修复**：强化提示信息，明确要求 AI 主动参与群聊，提供具体的行动指导。

```typescript
// 修复代码
groupStatusText = `\n\n---\nGROUP CHAT STATUS:\n${parts.join('\n\n')}\n\nACTIONS YOU CAN TAKE:\n1. If there are unresponded messages — reply to them using Bash: alma group send <chatId> "<message>"\n2. If the group has been quiet for >5 minutes — start a conversation, share something interesting, ask a question\n3. If someone said something you missed — respond now, it's not too late\n4. If someone shared opinions or feelings — show you noticed, react naturally\n\nBe proactive! You're a group member, not a passive observer. If there's ANY conversation worth joining, join it. Only skip if the group is genuinely idle with nothing to add.`;
```

### 问题 4: AI 容易忽略消息

**文件**: `electron/services/heartbeatService.ts`

**问题**：即使有了主动提示，AI 仍可能忽略需要响应的消息，特别是直接针对它的问题。

**修复**：进一步强化提示，明确要求使用 Bash 工具，并警告不要忽略消息。

```typescript
// 修复代码
groupStatusText = `\n\n---\nGROUP CHAT STATUS (REQUIRES ACTION — use Bash tool to send messages):\n${parts.join('\n\n')}\n\nYOU MUST USE THE BASH TOOL to interact with group chats. Commands:\n  alma group send <chatId> "<message>"  — send a message to a group\n  alma group history <chatId> 20         — view recent messages\n  alma people show <name>                — check someone's profile\n\nRULES:\n1. If there are unresponded messages directed at you — YOU MUST REPLY using alma group send\n2. If someone asked you a question — ANSWER IT, don't ignore\n3. If the group has been quiet >10 min and you have something to say — initiate conversation\n4. DO NOT just reply HEARTBEAT_OK if there are pending messages — that means you're ignoring people\n\nIMPORTANT: You need the Bash tool to send messages. If you see unresponded messages, use Bash to run alma group send.`;
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `5e5a2e4` | 连接群聊状态服务并添加群聊发送命令 |
| `87e9cee` | 优化心跳提示，要求 AI 更加主动参与群聊 |
| `d89b139` | 强化提示确保 AI 使用 Bash 工具，不忽略消息 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能失效** | 高 | 心跳监控无法获取群聊状态，监控功能完全失效 |
| **交互缺失** | 高 | AI 无法主动向群聊发送消息，缺少重要功能 |
| **响应不及时** | 中 | AI 对群聊消息响应过于被动，用户体验差 |
| **消息遗漏** | 中 | AI 容易忽略直接针对它的问题和消息 |

## 经验教训

### 1. 服务连接应避免过度防御性编程

在连接不同服务时，过度的空值检查可能阻止正常的功能连接。应该相信闭包和延迟执行的机制，让运行时解析依赖关系。

**行动项**: 审查所有服务连接代码，识别可能阻止正常功能的过度防御性检查。

### 2. AI 提示需要足够明确和强制性

对于需要 AI 执行特定行为的场景，提示信息必须足够明确和强制性。温和的建议性语言容易被 AI 忽略，特别是在复杂的上下文中。

**行动项**: 制定 AI 提示编写规范，确保关键行为指令足够明确。

### 3. 功能完整性需要端到端验证

新功能的开发应该确保从数据获取到用户交互的完整链路都能正常工作，不能只关注单个组件的实现。

**行动项**: 建立功能开发的端到端验证清单。

## 预防措施

### 短期

- [ ] 添加心跳服务群聊功能的集成测试
- [ ] 验证所有 AI 提示的有效性和明确性
- [ ] 测试群聊发送命令的错误处理机制

### 长期

- [ ] 建立 AI 行为监控和分析系统
- [ ] 实现心跳服务的健康检查和状态报告
- [ ] 开发 AI 提示效果的 A/B 测试框架

## 相关文档

- `electron/services/heartbeatService.ts` - 心跳监控服务主要逻辑
- `electron/server.ts` - 服务连接和初始化
- `bin/alma` - CLI 命令行工具
- `package-lock.json` - 版本更新记录