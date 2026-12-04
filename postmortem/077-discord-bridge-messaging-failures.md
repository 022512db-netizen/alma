# Postmortem: Discord消息桥接功能故障

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-077 |
| **严重级别** | P1 - 高 (核心功能完全失效) |
| **影响范围** | 所有使用 Discord 桥接功能的用户，包括群聊和私聊 |
| **发生时间** | 2026-02-19 00:57:12 ~ 2026-02-19 01:37:22 |
| **持续时间** | 约 40 分钟 |
| **修复 Commits** | 5 个 |

## 事故描述

Discord 桥接功能出现多个严重故障，导致机器人完全无法正常工作：

1. **消息完全被忽略**：由于配置解析错误，机器人忽略所有来自 Discord 的消息
2. **私聊功能失效**：所有 Discord 私聊消息被静默丢弃，用户无法与机器人进行私聊
3. **变量未定义错误**：群聊判断变量 `isGroupChat` 未定义，导致程序崩溃
4. **消息重复发送**：AI 通过工具发送消息后，又重复发送相同内容
5. **并发竞争条件**：多个生成完成事件同时处理，造成消息重复

这是一个涉及**核心功能完全失效**的严重问题，用户完全无法使用 Discord 桥接功能。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-02-19 00:57:12 | 修复配置解析错误，机器人开始接收消息 | `922aac9f` |
| 2026-02-19 01:02:43 | 启用私聊功能 | `ae53dd72` |
| 2026-02-19 01:08:44 | 修复群聊判断变量传递 | `fe297455` |
| 2026-02-19 01:34:54 | 防止消息重复发送 | `372a7d75` |
| 2026-02-19 01:37:22 | 防止工具和文本消息重复 | `b0751866` |

## 根因分析

### 问题 1: Discord 机器人配置解析错误

**文件**: `electron/server.ts`

**问题**：`allowedGuildIds` 和 `allowedChannelIds` 在数据库中存储为 JSON 字符串，但代码直接使用，导致类型不匹配。机器人的访问控制逻辑期望数组，但收到的是字符串，造成所有消息被拒绝。

```typescript
// 问题代码
{
    enabled: discord.enabled,
    botToken: discord.botToken,
    allowedGuildIds: discord.allowedGuildIds || [],
    allowedChannelIds: discord.allowedChannelIds || [],
}
```

**修复**：添加 JSON 解析逻辑，确保配置项始终是数组格式。

```typescript
// 修复代码
allowedGuildIds: Array.isArray(discord.allowedGuildIds)
    ? discord.allowedGuildIds
    : (() => {
          try {
              const v = JSON.parse(discord.allowedGuildIds);
              return Array.isArray(v) ? v : [];
          } catch {
              return [];
          }
      })(),
allowedChannelIds: Array.isArray(discord.allowedChannelIds)
    ? discord.allowedChannelIds
    : (() => {
          try {
              const v = JSON.parse(discord.allowedChannelIds);
              return Array.isArray(v) ? v : [];
          } catch {
              return [];
          }
      })(),
```

### 问题 2: Discord 私聊消息被硬编码拒绝

**文件**: `electron/channels/discord-bot.ts`

**问题**：访问控制逻辑中硬编码拒绝所有 DM（私聊）消息，导致用户无法与机器人进行私聊对话。

```typescript
// 问题代码
// Access control
// NOTE: Discord DMs are a separate entry point; if you only whitelist guild/channel,
// DMs would otherwise bypass the checks.
if (isDM) {
    return;
}
```

**修复**：移除对 DM 的硬编码拒绝，仅对群聊消息进行白名单检查。

```typescript
// 修复代码
// Access control for guild messages
// DMs are allowed through (private conversation with the bot)
if (isGuild) {
    if (this.allowedGuildIds.size > 0 && !this.allowedGuildIds.has(msg.guild!.id)) return;
    if (this.allowedChannelIds.size > 0 && !this.allowedChannelIds.has(channelId)) return;
}
```

### 问题 3: 群聊判断变量未传递

**文件**: `electron/channels/discord-bot.ts`, `electron/channels/discord-bridge.ts`

**问题**：`DiscordBridge.handleMessage()` 方法中使用了未定义的 `isGroupChat` 变量，但 `DiscordBot` 没有传递群聊判断信息。

```typescript
// 问题代码 (discord-bridge.ts)
private handleMessage(
    channelId: string,
    userId: string,
    text: string,
    username?: string,
    userMessageId?: string,
    imagePaths?: string[]
): Promise<void> {
    // isGroupChat 变量未定义
    const mappingUserId = 'group';
}
```

**修复**：从 `DiscordBot` 传递 `isGuild` 参数到 `handleMessage` 方法。

```typescript
// 修复代码 (discord-bot.ts)
this.onMessage(channelId, userId, processedText, username, msg.id, imagePaths.length > 0 ? imagePaths : undefined, isGuild);

// 修复代码 (discord-bridge.ts)
private handleMessage(
    channelId: string,
    userId: string,
    text: string,
    username?: string,
    userMessageId?: string,
    imagePaths?: string[],
    isGuild?: boolean
): Promise<void> {
    const isGroupChat = !!isGuild;
    const mappingUserId = isGroupChat ? 'group' : userId;
}
```

### 问题 4: 消息重复发送的并发问题

**文件**: `electron/channels/discord-bridge.ts`

**问题**：`handleGenerationCompleted` 方法中的重复检查逻辑存在时序问题，多个生成完成事件可能同时触发，导致消息重复发送。

```typescript
// 问题代码
if (gen?.responseSent) return;

if (!gen) {
    if (this.recentlySentThreads.has(data.threadId)) return;
    // 处理逻辑
}
```

**修复**：在处理开始时立即标记线程，防止并发处理。

```typescript
// 修复代码
if (gen?.responseSent) return;
if (this.recentlySentThreads.has(data.threadId)) return;

// Mark early to prevent any concurrent delivery
this.recentlySentThreads.add(data.threadId);
setTimeout(() => this.recentlySentThreads.delete(data.threadId), 60_000);

if (!gen) {
    // 处理逻辑
}
```

### 问题 5: AI 工具和文本回复内容重复

**文件**: `electron/channels/discord-bridge.ts`

**问题**：AI 使用 `alma discord send` 工具发送消息后，又在文本回复中包含相同内容，`handleGenerationCompleted` 读取文本部分并再次发送。

**修复**：解析工具部分中的 `alma discord send` 命令，检测已发送的消息内容，如果文本回复与工具发送的内容相同则跳过。

```typescript
// 修复代码
// Dedup: if AI already sent the same text via `alma discord send` tool, skip it
try {
    const messages = databaseService.getMessagesByThreadId(data.threadId);
    const lastAsst = [...messages].reverse().find((m: any) => {
        const msg = typeof m.message === 'string' ? JSON.parse(m.message) : m.message;
        return msg.role === 'assistant';
    });
    if (lastAsst) {
        const msg = typeof lastAsst.message === 'string' ? JSON.parse(lastAsst.message) : lastAsst.message;
        const toolParts = (msg.parts || []).filter((p: any) => (p.type || '').startsWith('tool-'));
        const sentViaTool = new Set<string>();
        for (const tp of toolParts) {
            const cmd = tp.input?.command || '';
            // Match: alma discord send <channelId> "message" or alma discord dm <userId> "message"
            const m = cmd.match(/alma\s+discord\s+(?:send|dm)\s+\S+\s+"([^"]+)"/);
            if (m) sentViaTool.add(m[1]);
        }
        if (sentViaTool.size > 0) {
            const normalizedFinal = finalText.replace(/[''""]/g, '').trim();
            for (const sent of sentViaTool) {
                const normalizedSent = sent.replace(/[''""]/g, '').trim();
                if (normalizedFinal === normalizedSent) {
                    debugLog('[DiscordBridge] Skipping duplicate — text already sent via alma discord send tool');
                    finalText = '';
                    break;
                }
            }
        }
    }
} catch {
    /* ignore dedup errors */
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `922aac9f` | 修复配置解析错误，启用机器人消息接收 |
| `ae53dd72` | 移除私聊消息的硬编码拒绝 |
| `fe297455` | 传递群聊判断参数，修复变量未定义 |
| `372a7d75` | 添加早期标记防止并发重复发送 |
| `b0751866` | 智能去重工具和文本消息内容 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全失效** | 严重 | Discord 机器人完全无法接收和处理消息 |
| **私聊功能缺失** | 严重 | 用户无法通过 Discord DM 与机器人交互 |
| **程序崩溃** | 高 | 群聊消息处理时因变量未定义导致崩溃 |
| **消息重复** | 中 | AI 发送重复消息，影响用户体验 |
| **并发问题** | 中 | 高负载时消息可能重复发送 |

## 经验教训

### 1. 配置数据类型一致性

数据库存储的配置项可能经过序列化，使用时必须进行类型检查和转换。不能假设从数据库读取的数据与预期类型一致。

**行动项**: 为所有配置项添加类型验证和转换逻辑，建立配置模式验证机制。

### 2. 功能开关的明确文档化

硬编码的功能禁用（如 DM 拒绝）应该有清晰的文档说明原因，避免在后续维护中产生困惑。

**行动项**: 审查所有硬编码的功能限制，添加详细注释或配置化。

### 3. 接口参数完整性

跨模块调用时，必须确保所有必要的上下文信息都被传递，避免在被调用方使用未定义的变量。

**行动项**: 建立接口参数检查的 ESLint 规则，强制进行参数完整性验证。

### 4. 并发控制的防御性编程

异步操作的重复检查应该在处理开始时立即执行，而不是在处理过程中，避免竞争条件。

**行动项**: 建立异步操作的标准模式，在所有并发敏感的地方应用一致的锁机制。

## 预防措施

### 短期

- [ ] 为 Discord 桥接功能添加端到端测试
- [ ] 实现配置项的运行时类型验证
- [ ] 添加消息处理流程的监控和告警
- [ ] 建立重复消息检测的单元测试

### 长期

- [ ] 重构配置系统，统一配置项的存储和读取格式
- [ ] 实现更完善的并发控制框架
- [ ] 建立跨模块接口的自动化验证
- [ ] 设计消息去重的通用机制

## 相关文档

- `electron/server.ts` - 配置解析和服务初始化
- `electron/channels/discord-bot.ts` - Discord 机器人核心逻辑
- `electron/channels/discord-bridge.ts` - Discord 桥接服务
- `electron/tools/permissionManager.ts` - 相关的并发控制模式参考