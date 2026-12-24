# Postmortem: Discord消息处理问题修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-078 |
| **严重级别** | P1 - 高 (核心功能完全失效) |
| **影响范围** | 所有 Discord 集成用户，包括群组聊天和私聊用户 |
| **发生时间** | 2026-02-19 00:57 ~ 2026-02-19 01:42 |
| **持续时间** | 约 45 分钟 |
| **修复 Commits** | 6 个 |

## 事故描述

Discord 集成功能出现多重严重问题，导致用户无法正常使用 Discord 机器人进行交互：

1. **消息完全丢失**：由于配置解析错误，机器人忽略所有来自群组的消息
2. **私聊功能失效**：Discord 私聊消息被完全阻止，用户无法与机器人进行一对一对话
3. **重复消息发送**：AI 通过工具发送消息后，系统再次发送相同内容，造成用户困扰
4. **变量作用域错误**：代码中使用未定义变量导致功能异常
5. **文件发送混乱**：AI 错误使用发送工具导致文件路径以文本形式发送而非附件
6. **并发处理缺陷**：同一会话的多个生成请求导致消息重复处理

这是一个**核心功能完全失效**的严重事故，导致 Discord 集成基本不可用。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 00:57 | **修复核心问题**：配置解析和内存清理问题 | `7765f969` |
| 01:02 | 修复私聊消息被阻止问题 | `10e0d340` |
| 01:08 | 修复群组聊天变量作用域错误 | `4acd6a1d` |
| 01:34 | 修复重复消息发送问题 | `e58ec755` |
| 01:37 | 修复消息去重逻辑 | `eea0d052` |
| 01:42 | 完善系统提示和文件发送说明 | `0714e683` |

## 根因分析

### 问题 1: 配置数据类型错误导致消息完全丢失

**文件**: `electron/server.ts`

**问题**：Discord 配置中的 `allowedGuildIds` 和 `allowedChannelIds` 在数据库中存储为 JSON 字符串，但代码直接当作数组使用，导致类型检查失败，所有群组消息被忽略。

```typescript
// 问题代码
allowedGuildIds: discord.allowedGuildIds || [],
allowedChannelIds: discord.allowedChannelIds || [],
```

**修复**：添加 JSON 字符串解析逻辑，兼容数组和字符串两种格式。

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
```

### 问题 2: 私聊消息被完全阻止

**文件**: `electron/channels/discord-bot.ts`

**问题**：代码逻辑错误地将所有私聊（DM）消息直接拒绝，导致用户无法与机器人进行一对一对话。

```typescript
// 问题代码
if (isDM) {
    return;  // 直接拒绝所有私聊消息
}
```

**修复**：移除对私聊消息的阻止，只对群组消息进行访问控制检查。

```typescript
// 修复代码
// 访问控制仅适用于群组消息
// 私聊消息允许通过（与机器人的私人对话）
if (isGuild) {
    if (this.allowedGuildIds.size > 0 && !this.allowedGuildIds.has(msg.guild!.id)) return;
    if (this.allowedChannelIds.size > 0 && !this.allowedChannelIds.has(channelId)) return;
}
```

### 问题 3: 变量作用域错误

**文件**: `electron/channels/discord-bridge.ts`

**问题**：`handleMessage` 方法中使用未定义的 `isGroupChat` 变量，但该变量只在某些条件分支中定义，导致运行时错误。

```typescript
// 问题代码（隐含）
// isGroupChat 变量未在所有执行路径中定义
const mappingUserId = 'group';  // 硬编码为 'group'
```

**修复**：通过函数参数传递 `isGuild` 标志，并在函数开始时定义 `isGroupChat` 变量。

```typescript
// 修复代码
handleMessage(
    channelId: string,
    userId: string,
    text: string,
    username?: string,
    userMessageId?: string,
    imagePaths?: string[],
    isGuild?: boolean
): Promise<void> {
    const isGroupChat = !!isGuild;
    // 使用 'group' userId 用于群组频道，实际 userId 用于私聊
    const mappingUserId = isGroupChat ? 'group' : userId;
}
```

### 问题 4: 并发消息处理导致重复发送

**文件**: `electron/channels/discord-bridge.ts`

**问题**：`handleGenerationCompleted` 方法缺乏早期重复检查，同一线程的多个并发请求可能都通过初始检查，导致重复处理。

```typescript
// 问题代码
const gen = this.activeGenerations.get(data.threadId);
if (gen?.responseSent) return;

if (!gen) {
    if (this.recentlySentThreads.has(data.threadId)) return;
    // 后续处理逻辑...
}
```

**修复**：在方法开始时立即标记线程，防止任何并发处理。

```typescript
// 修复代码
if (gen?.responseSent) return;
if (this.recentlySentThreads.has(data.threadId)) return;

// 提前标记以防止任何并发传递
this.recentlySentThreads.add(data.threadId);
setTimeout(() => this.recentlySentThreads.delete(data.threadId), 60_000);
```

### 问题 5: AI 工具使用导致消息重复

**文件**: `electron/channels/discord-bridge.ts`

**问题**：AI 使用 `alma discord send` 工具发送消息后，又在文本回复中包含相同内容，导致同一消息被发送两次。

**修复**：添加去重逻辑，通过解析工具执行命令检测已发送的消息，避免重复发送。

```typescript
// 修复代码
const toolParts = (msg.parts || []).filter((p: any) => (p.type || '').startsWith('tool-'));
const sentViaTool = new Set<string>();
for (const tp of toolParts) {
    const cmd = tp.input?.command || '';
    // 匹配: alma discord send <channelId> "message" 或 alma discord dm <userId> "message"
    const m = cmd.match(/alma\s+discord\s+(?:send|dm)\s+\S+\s+"([^"]+)"/);
    if (m) sentViaTool.add(m[1]);
}
```

### 问题 6: AI 文件发送指导不准确

**文件**: `electron/channels/discord-bridge.ts`

**问题**：系统提示没有明确区分文件路径自动提取功能和 `alma discord send` 工具的使用场景，导致 AI 错误地使用工具发送文件路径。

```typescript
// 问题描述（系统提示不够明确）
// 原提示没有强调不要用工具发送文件路径
```

**修复**：明确指导 AI 只在文本回复中包含文件路径，不要使用工具发送文件路径。

```typescript
// 修复代码
IMPORTANT: Do NOT use \`alma discord send\` to send file paths — that only sends raw text. Just put the file path directly in your reply text and the system will auto-detect and send it as an attachment. Only use \`alma discord send\` for sending text to OTHER channels you're not currently chatting in.
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `7765f969` | **核心修复**：配置解析错误和内存清理参数遗漏 |
| `10e0d340` | 允许 Discord 私聊消息（之前被静默丢弃） |
| `4acd6a1d` | 修复 isGroupChat 未定义错误，从 bot 传递 isGuild 参数 |
| `e58ec755` | 防止重复的 Discord 消息传递 |
| `eea0d052` | 通过 alma discord send 工具去重消息 |
| `0714e683` | 澄清 Discord 系统提示 - 不要用工具发送文件路径 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全失效** | 严重 | Discord 群组消息无法被机器人接收和处理 |
| **私聊功能缺失** | 严重 | 用户无法与机器人进行私聊对话 |
| **重复消息骚扰** | 高 | 同一消息被发送多次，影响用户体验 |
| **文件发送异常** | 中 | 文件路径作为文本发送而非附件 |
| **系统不稳定** | 中 | 变量错误可能导致应用崩溃 |

## 经验教训

### 1. 数据类型一致性至关重要

数据库存储格式与代码期望格式不匹配会导致静默失败。特别是在配置管理中，需要建立明确的数据格式规范。

**行动项**: 实现配置数据的类型验证和自动转换机制。

### 2. 访问控制逻辑需要全面测试

访问控制是安全关键功能，错误的逻辑可能完全阻断合法用户，或者意外允许不当访问。

**行动项**: 为所有访问控制路径创建自动化测试用例。

### 3. 变量作用域和函数签名设计

函数参数和变量作用域设计不当会导致运行时错误，特别是在异步和回调密集的环境中。

**行动项**: 启用 TypeScript 严格模式，增强编译时检查。

### 4. 并发和重复处理防护

在消息驱动的系统中，必须从设计阶段就考虑并发处理和重复事件的防护机制。

**行动项**: 建立标准的幂等性处理模式和文档。

## 预防措施

### 短期

- [ ] 为 Discord 集成添加端到端自动化测试
- [ ] 实现配置数据的运行时类型验证
- [ ] 添加消息处理的详细日志记录
- [ ] 创建 Discord 功能的手动测试清单

### 长期

- [ ] 重构配置管理系统，统一数据格式处理
- [ ] 实现标准化的消息去重和幂等性框架  
- [ ] 建立 AI 工具使用的最佳实践文档
- [ ] 设计统一的外部集成测试框架

## 相关文档

- `electron/server.ts` - 配置管理和内存处理主要修改
- `electron/channels/discord-bot.ts` - Discord 机器人消息接收逻辑
- `electron/channels/discord-bridge.ts` - Discord 桥接服务和消息处理
- `electron/services/databaseService.ts` - 数据库交互服务
- `electron/services/channelMappingService.ts` - 频道映射管理