# Postmortem: 心跳服务与消息发送同步问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-070 |
| **严重级别** | P1 - 高 (服务重复执行) |
| **影响范围** | 所有使用 Telegram 群组心跳服务的用户 |
| **发生时间** | 2026-02-13 |
| **持续时间** | 约 8 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

心跳服务出现严重的消息重复发送问题，同一条消息（如"nose adjustment"）会在每个心跳周期重复发送，最多重复 15+ 次。根因在于 Alma CLI 的群组消息发送功能直接调用 Telegram API，绕过了 TelegramBot 的状态跟踪机制，导致心跳服务无法识别消息已经发送，持续认为有"未响应的消息"需要处理。同时，心跳线程的消息历史没有清理，造成上下文污染，使 AI 模型基于错误的历史上下文重复执行相同的动作。

这个问题影响所有启用了 Telegram 群组心跳功能的用户，造成消息轰炸和用户体验严重下降。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-13 07:41 | 临时修复：清理心跳线程防止上下文污染循环 | `4e2a986e` |
| 02-13 07:47 | **主要修复**：alma 群组发送通过 TelegramBot.sendMessage | `0a735304` |
| 02-13 07:49 | 回退：移除心跳线程清理（根因已在群组发送中修复） | `b844e61e` |

## 根因分析

### 核心问题：Alma CLI 绕过 TelegramBot 状态跟踪

系统设计中，TelegramBot 类负责跟踪群组消息状态，包括 `lastBotReplyTime` 和 `groupHistory`，但 Alma CLI 的群组发送功能直接调用 Telegram API，绕过了这个跟踪机制。

### 问题 1: Alma CLI 直接调用 Telegram API

**文件**: `bin/alma`

**问题**：CLI 工具直接调用 `https://api.telegram.org/bot${botToken}/sendMessage`，不更新内部状态跟踪

```javascript
// 问题代码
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
```

**修复**：通过 Alma API 发送消息，确保状态跟踪正确更新

```javascript
// 修复代码
try {
    const result = await api('POST', `/api/groups/${chatId}/send`, { message });
    if (result?.ok || result?.messageId) {
        console.log(`✅ Message sent to group ${chatId}`);
    } else {
        console.error('Failed:', result?.error || result?.description || 'unknown error');
    }
} catch {
    // Fallback: direct Telegram API (in case /api/groups/:chatId/send doesn't exist yet)
    // ... fallback code
}
```

### 问题 2: 缺少群组消息发送 API 端点

**文件**: `electron/server.ts`

**问题**：服务器缺少 `/api/groups/:chatId/send` 端点，无法通过统一接口发送群组消息

**修复**：添加新的 API 端点，通过 MessageBridge 调用 TelegramBot

```typescript
// 修复代码
this.app.post('/api/groups/:chatId/send', async (req, res) => {
    try {
        const chatId = Number(req.params.chatId);
        const { message } = req.body;
        if (!chatId || isNaN(chatId)) return res.status(400).json({ error: 'Invalid chatId' });
        if (!message) return res.status(400).json({ error: 'Message required' });
        if (!this.messageBridge) return res.status(400).json({ error: 'Telegram bot not active' });
        const messageId = await this.messageBridge.sendGroupMessage(chatId, message);
        res.json({ ok: true, messageId });
    } catch (error: any) {
        res.status(500).json({ error: error.message });
    }
});
```

### 问题 3: MessageBridge 缺少群组消息发送方法

**文件**: `electron/channels/message-bridge.ts`

**问题**：MessageBridge 没有提供群组消息发送的封装方法

**修复**：添加 `sendGroupMessage` 方法，确保通过 TelegramBot 发送

```typescript
// 修复代码
async sendGroupMessage(chatId: number, text: string): Promise<number | null> {
    if (!this.bot) return null;
    // sendMessage already updates groupHistory + lastBotReplyTime internally
    return this.bot.sendMessage(chatId, text);
}
```

### 问题 4: 心跳线程上下文污染

**文件**: `electron/services/heartbeatService.ts`

**问题**：心跳线程的消息历史累积，导致 AI 模型基于错误的上下文重复执行动作

```typescript
// 问题：缺少线程清理机制
} catch (err) {
    console.error('[Heartbeat] Failed to process response:', err);
}
```

**修复**：在每个心跳周期结束后清理线程消息（后来发现根因修复后不需要）

```typescript
// 修复代码（后被回退）
} finally {
    // Clean up thread messages to prevent context pollution
    // Each heartbeat should start fresh — old context causes repeat loops
    try {
        const allMessages = databaseService.getMessagesByThreadId(threadId);
        if (allMessages.length > 0) {
            const db = databaseService.getSqlite();
            db.prepare('DELETE FROM chat_messages WHERE thread_id = ?').run(threadId);
            console.log(`[Heartbeat] Cleared ${allMessages.length} messages from heartbeat thread`);
        }
    } catch (cleanupErr) {
        console.error('[Heartbeat] Failed to clean up thread:', cleanupErr);
    }
}
```

## 复现步骤

1. 配置 Telegram 群组心跳服务
2. 使用 `alma group send <chatId> <message>` 发送消息到群组
3. 等待下一个心跳周期触发
4. 观察：
   - 心跳服务会重复发送相同的消息
   - 每个心跳周期都认为有"未响应的消息"
   - 消息会重复 15+ 次直到手动停止

## 修复方案

### 1. 统一消息发送路径

所有群组消息发送都应该通过 TelegramBot 类进行，确保状态跟踪的一致性：

```
CLI 命令 → /api/groups/:chatId/send → MessageBridge.sendGroupMessage → TelegramBot.sendMessage
```

这样可以确保 `lastBotReplyTime` 和 `groupHistory` 得到正确更新。

### 2. API 层面的状态同步

在服务器层面提供统一的群组消息发送接口，避免直接调用 Telegram API：

```typescript
// 通过 MessageBridge 确保状态同步
const messageId = await this.messageBridge.sendGroupMessage(chatId, message);
```

### 3. 避免不必要的数据清理

最初的线程清理方案虽然能缓解症状，但治标不治本。真正的解决方案是修复状态同步问题，避免产生错误的上下文。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `4e2a986e` | 临时修复：清理心跳线程防止上下文污染循环 |
| `0a735304` | **主要修复**：统一消息发送路径，修复状态跟踪 |
| `b844e61e` | 回退临时修复：根因已解决，无需线程清理 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **消息轰炸** | 严重 | 相同消息重复发送 15+ 次 |
| **群组干扰** | 高 | 影响 Telegram 群组的正常使用 |
| **资源浪费** | 中 | 大量重复的 API 调用和数据库操作 |
| **用户困惑** | 中 | 用户无法理解为什么消息重复发送 |

## 经验教训

### 1. 状态跟踪的一致性

在分布式系统中，所有修改状态的操作都应该通过统一的接口进行，避免直接调用外部 API 绕过内部状态管理。

**行动项**: 审查所有直接调用外部 API 的代码，确保状态同步的一致性。

### 2. 症状修复 vs 根因修复

最初的线程清理方案属于症状修复，虽然能缓解问题，但没有解决根本原因。正确的方法是找到真正的根因并修复。

**行动项**: 建立根因分析的标准流程，避免过度依赖症状修复。

### 3. API 设计的完整性

CLI 工具需要的功能应该在 API 层面得到完整支持，避免绕过正常的业务逻辑流程。

**行动项**: 完善 API 设计，确保所有客户端需要的功能都有对应的端点。

## 预防措施

### 短期

- [ ] 审查所有 Telegram API 直接调用，确保通过 TelegramBot 类
- [ ] 添加心跳服务重复消息检测的监控告警
- [ ] 完善群组消息 API 的单元测试

### 长期

- [ ] 实现统一的外部 API 调用中间件，强制状态同步
- [ ] 建立 CLI 工具与 API 服务的接口规范
- [ ] 添加心跳服务的集成测试，覆盖消息发送场景

## 架构建议

### 推荐的消息发送架构

```
任何消息发送请求
    │
    ├─ API 端点验证
    │       │
    │       ├─ MessageBridge
    │       │       │
    │       │       └─ TelegramBot.sendMessage
    │       │               │
    │       │               ├─ 更新 lastBotReplyTime
    │       │               ├─ 更新 groupHistory
    │       │               └─ 调用 Telegram API
    │       │
    │       └─ 返回结果
    │
    └─ 状态同步完成
```

## 相关文档

- `bin/alma` - CLI 工具主文件，修复群组消息发送路径
- `electron/server.ts` - API 服务器，添加群组消息发送端点
- `electron/channels/message-bridge.ts` - 消息桥接服务，添加群组消息方法
- `electron/services/heartbeatService.ts` - 心跳服务，临时线程清理方案