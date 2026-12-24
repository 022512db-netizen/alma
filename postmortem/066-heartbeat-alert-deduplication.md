# Postmortem: 心跳告警去重功能修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-066 |
| **严重级别** | P2 - 中等 (服务质量问题) |
| **影响范围** | 所有使用心跳监控和 Telegram 机器人的用户 |
| **发生时间** | 2026-02-12 |
| **持续时间** | 约 38 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

心跳监控系统和 Telegram 机器人服务出现多个功能缺陷，导致用户体验下降和系统可靠性问题：

1. **告警重复发送**：相同的心跳错误告警被重复发送到 Telegram，造成告警疲劳和噪音
2. **群组历史数据丢失**：机器人重启后丢失群组聊天历史，影响上下文感知能力
3. **长轮询超时问题**：Telegram API 长轮询配置不当，导致不必要的超时错误
4. **错误日志不完整**：网络错误缺少详细信息，难以调试问题

这些问题影响了监控系统的有效性和用户交互体验，特别是在系统重启和网络不稳定的情况下。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-12 21:02 | 修复心跳告警去重机制 | `6980bda` |
| 02-12 21:40 | 修复群组历史恢复和轮询超时 | `8cd1ac9` |

## 根因分析

### 问题 1: 心跳告警重复发送

**文件**: `electron/services/heartbeatService.ts`

**问题**：心跳监控服务缺少告警去重机制，相同的错误会被重复发送到 Telegram，导致告警风暴。

```typescript
// 问题代码 - 缺少去重逻辑
// Something needs attention - deliver to Telegram
if (this.sendToTelegram && this.config.targetChatId) {
    const alertText = `💓 Heartbeat Alert:\n\n${responseText}`;
    // 直接发送，没有去重检查
}
```

**修复**：添加基于内容的告警去重机制，追踪最后一次告警内容和计数。

```typescript
// 修复代码 - 添加去重机制
// Dedup: track last alert text to avoid spamming the same error
private lastAlertText: string | null = null;
private lastAlertCount = 0;

// Dedup: don't send the same alert repeatedly
const alertKey = responseText.substring(0, 200);
if (alertKey === this.lastAlertText) {
    this.lastAlertCount++;
    if (this.lastAlertCount >= 3) {
        console.log(`[Heartbeat] Suppressing duplicate alert (${this.lastAlertCount}x):`, alertKey.substring(0, 80));
        return;
    }
} else {
    this.lastAlertText = alertKey;
    this.lastAlertCount = 1;
}
```

### 问题 2: 长轮询超时配置不当

**文件**: `electron/channels/telegram-bot.ts`

**问题**：Telegram API 长轮询设置了 30 秒服务端超时，但客户端 networkFetch 也有 30 秒超时，导致竞争条件和不必要的超时错误。

```typescript
// 问题代码 - 服务端和客户端超时冲突
const result = await this.apiCall('getUpdates', {
    offset: this.offset,
    timeout: 30, // 30秒服务端等待时间
    allowed_updates: ['message', 'callback_query'],
});
```

**修复**：将服务端超时调整为 15 秒，确保在客户端 30 秒超时内完成。

```typescript
// 修复代码 - 调整超时配置
const result = await this.apiCall('getUpdates', {
    offset: this.offset,
    timeout: 15, // 15s server-side wait, fits within networkFetch's 30s client timeout
    allowed_updates: ['message', 'callback_query'],
});
```

### 问题 3: 群组历史数据未恢复

**文件**: `electron/channels/telegram-bot.ts`

**问题**：机器人重启后没有从磁盘日志文件恢复群组聊天历史和最后回复时间，导致上下文丢失。

**修复**：添加启动时从今日日志文件恢复群组历史的功能。

```typescript
// 修复代码 - 恢复群组历史数据
// Restore recent group history and lastBotReplyTime from today's log files
const today = new Date().toISOString().split('T')[0];
for (const gid of groupIds) {
    const chatId = Number(gid);
    const todayLog = pathMod.default.join(groupsDir, `${gid}_${today}.log`);
    if (!fsMod.existsSync(todayLog)) continue;

    const content = fsMod.readFileSync(todayLog, 'utf-8');
    const lines = content.split('\n').filter((l: string) => l.trim());
    // Take last 30 lines for recent history
    const recentLines = lines.slice(-30);
    const history: Array<{ from: string; text: string; isBot: boolean; timestamp: number }> = [];
    let lastBotReply = 0;

    for (const line of recentLines) {
        // Format: [HH:MM] [Name]: text  or  [HH:MM] [Alma]: text
        const match = line.match(/^\[(\d{2}:\d{2})\]\s*\[([^\]]+)\]:\s*(.*)/);
        if (!match) continue;
        const [, time, from, text] = match;
        const isBot = from === 'Alma';
        // Reconstruct approximate timestamp from today + time
        const [h, m] = time.split(':').map(Number);
        const ts = new Date();
        ts.setHours(h, m, 0, 0);
        const timestamp = ts.getTime();

        history.push({ from, text: text.substring(0, 300), isBot, timestamp });
        if (isBot && timestamp > lastBotReply) lastBotReply = timestamp;
    }

    if (history.length > 0) {
        this.groupHistory.set(chatId, history);
    }
    if (lastBotReply > 0) {
        this.lastBotReplyTime.set(chatId, lastBotReply);
    }
}
```

### 问题 4: 错误日志信息不完整

**文件**: `electron/channels/telegram-bot.ts`

**问题**：网络轮询错误日志缺少 cause 信息，难以定位问题根源。

```typescript
// 问题代码 - 错误信息不完整
console.error(`[TelegramBot] Poll error (attempt ${this.consecutiveErrors}):`, err);
```

**修复**：添加错误的 cause 信息到日志中。

```typescript
// 修复代码 - 完整错误信息
console.error(`[TelegramBot] Poll error (attempt ${this.consecutiveErrors}):`, err, (err as Error)?.cause || '');
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `6980bda` | 为心跳告警添加去重机制，抑制重复错误告警 |
| `8cd1ac9` | 修复群组历史恢复、轮询超时、告警去重和错误日志 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **告警疲劳** | 中 | 相同错误重复发送告警，降低告警有效性 |
| **上下文丢失** | 中 | 机器人重启后丢失聊天历史，影响智能交互 |
| **连接不稳定** | 低 | 长轮询超时导致不必要的连接重建 |
| **调试困难** | 低 | 错误日志信息不完整，问题定位困难 |

## 经验教训

### 1. 告警系统需要内置去重机制

对于监控告警系统，必须从设计阶段就考虑去重策略，防止告警风暴。简单的内容匹配和计数器可以有效减少重复告警。

**行动项**: 为所有告警系统建立标准的去重模式和配置。

### 2. 长轮询超时配置需要考虑整个调用链

设置长轮询超时时，需要考虑从服务端到客户端的整个超时链条，确保服务端超时小于客户端超时，避免竞争条件。

**行动项**: 建立网络超时配置的最佳实践文档。

### 3. 状态恢复机制对服务连续性至关重要

对于有状态的服务，重启后的状态恢复机制是保证用户体验连续性的关键。需要识别关键状态并设计持久化恢复策略。

**行动项**: 审查所有有状态服务，确保关键状态有恢复机制。

### 4. 错误日志应该包含完整的上下文信息

调试网络和异步操作问题时，错误的 cause 链和上下文信息至关重要。应该标准化错误日志格式。

**行动项**: 建立统一的错误日志格式和上下文收集规范。

## 预防措施

### 短期

- [ ] 为所有监控告警添加去重机制审查
- [ ] 检查其他长轮询 API 的超时配置
- [ ] 完善错误日志的上下文信息收集

### 长期

- [ ] 设计统一的告警管理系统，支持配置化去重策略
- [ ] 实现服务状态的自动快照和恢复框架
- [ ] 建立网络超时和重试的统一配置管理

## 相关文档

- `electron/services/heartbeatService.ts` - 心跳监控服务
- `electron/channels/telegram-bot.ts` - Telegram 机器人核心逻辑