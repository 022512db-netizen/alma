# Postmortem: Discord桥接媒体文件处理问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-079 |
| **严重级别** | P1 - 高 (功能不可用) |
| **影响范围** | 所有使用 Discord 桥接的用户，涉及媒体文件发送和接收功能 |
| **发生时间** | 2026-02-21 |
| **持续时间** | 约 30 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

Discord 桥接系统的媒体文件处理存在多个关键缺陷，导致用户无法正常发送和接收图片、视频等媒体文件。主要问题包括：

1. **媒体文件路由错误**：当用户通过 API 发送媒体文件到 Discord 频道时，系统错误地将请求路由到 Telegram 桥接
2. **回复上下文图片丢失**：当用户回复包含图片的消息时，引用消息中的图片未被下载，导致 AI 无法看到用户询问的图片内容
3. **生成图片发送失败**：AI 生成的 base64 格式图片（如自拍照片）无法通过 Discord 桥接发送给用户

这些问题严重影响了 Discord 平台的用户体验，用户无法正常进行涉及媒体文件的交互。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-21 05:10 | 修复内联 base64 图片发送 | `426a5712` |
| 02-21 05:18 | 修复媒体文件 API 路由 | `3bf3e609` |
| 02-21 05:39 | 修复回复消息图片下载 | `0b2d5924` |

## 根因分析

### 问题 1: 媒体文件 API 路由错误

**文件**: `electron/server.ts`

**问题**：系统缺少平台检测机制，所有媒体文件发送请求都被默认路由到 Telegram 桥接，即使 chatId 对应的是 Discord 频道。

```typescript
// 问题代码
this.app.post('/api/chat/:chatId/send-photo', async (req, res) => {
    try {
        const chatId = Number(req.params.chatId);  // 强制转换为数字
        const { filePath, caption } = req.body;
        if (!chatId || isNaN(chatId)) return res.status(400).json({ error: 'Invalid chatId' });
        if (!this.messageBridge) return res.status(400).json({ error: 'Telegram bot not active' });
        const messageId = await this.messageBridge.sendGroupPhoto(chatId, filePath, caption);  // 直接使用 Telegram 桥接
        res.json({ ok: true, messageId });
    } catch (err) {
        res.status(500).json({ error: err.message });
    }
});
```

**修复**：添加 `detectPlatformForChatId` 方法，通过查询 `channel_mappings` 表检测平台类型，根据结果路由到正确的桥接服务。

```typescript
// 修复代码
private detectPlatformForChatId(chatId: string): 'telegram' | 'discord' | 'feishu' {
    try {
        const sqlite = databaseService.getSqlite();
        if (sqlite) {
            const row = sqlite.prepare('SELECT platform FROM channel_mappings WHERE external_chat_id = ? AND is_active = 1 LIMIT 1').get(chatId);
            if (row?.platform === 'discord') return 'discord';
            if (row?.platform === 'feishu') return 'feishu';
        }
    } catch {
        // ignore lookup errors
    }
    return 'telegram';
}

// 在路由中使用平台检测
const platform = this.detectPlatformForChatId(rawChatId);
if (platform === 'discord') {
    if (!this.discordBridge) return res.status(400).json({ error: 'Discord bot not active' });
    const messageId = await this.discordBridge.sendPhoto(rawChatId, filePath, caption);
    return res.json({ ok: true, messageId });
}
```

### 问题 2: 回复消息中图片未下载

**文件**: `electron/channels/discord-bot.ts`

**问题**：处理回复消息时，只提取了引用消息的文本内容，但忽略了消息中的附件（特别是图片），导致用户询问图片相关问题时 AI 无法获取图片内容。

```typescript
// 问题代码 - 只处理文本内容
if (message.reference?.messageId) {
    try {
        const referencedMsg = await message.channel.messages.fetch(message.reference.messageId);
        if (referencedMsg?.content) {
            const quotedText = referencedMsg.content.slice(0, 100);
            const isBotMsg = referencedMsg.author.id === this.botId;
            processedText = `[Replying to ${isBotMsg ? 'your' : referencedMsg.author.displayName + "'s"} message: "${quotedText}"] ${processedText}`;
        }
        // 缺少对附件的处理
    } catch {
        /* ignore */
    }
}
```

**修复**：添加对引用消息附件的下载逻辑，特别是图片文件的处理。

```typescript
// 修复代码
// Download attachments from referenced message (e.g. images user is asking about)
for (const attachment of Array.from(referencedMsg.attachments.values())) {
    try {
        const ext = path.extname(attachment.name || 'file') || '.bin';
        const isImage = /\.(jpg|jpeg|png|gif|webp|bmp)$/i.test(ext);
        if (isImage) {
            const resp = await fetch(attachment.url);
            const buffer = Buffer.from(await resp.arrayBuffer());
            const localPath = path.join(mediaDir, `discord_ref_${channelId}_${Date.now()}${ext}`);
            fs.writeFileSync(localPath, buffer);
            imagePaths.push(localPath);
        }
    } catch {
        // ignore download errors
    }
}
```

### 问题 3: Base64 生成图片发送失败

**文件**: `electron/channels/discord-bridge.ts`

**问题**：AI 生成的图片以 base64 格式存储在消息的 `parts` 中，但 Discord 桥接没有处理这些内联图片，导致用户无法看到生成的图片（如自拍照片）。

```typescript
// 问题代码 - 缺少对 base64 图片的处理
if (text) {
    await this.bot?.sendMessage(row.external_chat_id, text.substring(0, 2000));
}
// 直接结束，没有检查是否有内联图片
```

**修复**：在主发送流程和后备流程中都添加了 base64 图片检测和发送逻辑。

```typescript
// 修复代码
// Send inline base64 image parts (e.g. from selfie/image generation)
const messages = databaseService.getMessagesByThreadId(data.threadId);
const lastAsstForImages = [...messages].reverse().find((m: any) => {
    const msg = typeof m.message === 'string' ? JSON.parse(m.message) : m.message;
    return msg.role === 'assistant';
});
if (lastAsstForImages) {
    const msg = typeof lastAsstForImages.message === 'string' ? JSON.parse(lastAsstForImages.message) : lastAsstForImages.message;
    const imgParts = (msg.parts || []).filter((p: any) => p.type === 'file' && p.mediaType?.startsWith('image/') && p.url);
    const imgPart = imgParts.length > 0 ? imgParts[imgParts.length - 1] : null;
    if (imgPart) {
        const b64Match = imgPart.url.match(/^data:[^;]+;base64,(.+)$/s);
        if (b64Match) {
            const ext = imgPart.mediaType.includes('png') ? 'png' : 'jpg';
            const tmpPath = path.join(os.tmpdir(), `alma-discord-gen-${Date.now()}.${ext}`);
            fs.writeFileSync(tmpPath, Buffer.from(b64Match[1], 'base64'));
            await this.bot?.sendPhoto(row.external_chat_id, tmpPath);
            setTimeout(() => {
                try {
                    fs.unlinkSync(tmpPath);
                } catch {
                    // ignore cleanup errors
                }
            }, 60_000);
        }
    }
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `426a5712` | 修复内联 base64 图片发送功能，支持 AI 生成图片的 Discord 传输 |
| `3bf3e609` | 添加平台检测机制，正确路由媒体文件 API 请求到对应桥接 |
| `0b2d5924` | 修复回复消息图片下载，确保引用图片被正确处理 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **媒体文件发送失败** | 严重 | 通过 API 发送的图片/视频无法到达 Discord 用户 |
| **AI 图片生成不可见** | 高 | 用户无法看到 AI 生成的自拍等图片内容 |
| **上下文理解错误** | 中 | AI 无法看到回复消息中的图片，影响对话质量 |
| **功能完全不可用** | 严重 | Discord 平台的媒体交互功能完全失效 |

## 经验教训

### 1. 多平台桥接需要统一的路由机制

在支持多个消息平台时，API 层必须具备平台检测能力，不能假设所有请求都来自同一平台。硬编码的平台假设会导致路由错误。

**行动项**: 建立统一的桥接路由层，所有跨平台 API 都应通过平台检测进行路由。

### 2. 消息处理需要考虑完整的消息结构

处理消息回复时，不能只关注文本内容，还需要处理附件、嵌入内容等完整的消息结构，特别是在多媒体交互场景中。

**行动项**: 建立消息处理的完整性检查清单，确保所有消息组件都被正确处理。

### 3. 内联媒体内容需要专门的处理逻辑

Base64 编码的内联媒体内容与普通文件附件有不同的处理方式，需要在桥接层专门处理这类内容的格式转换和临时文件管理。

**行动项**: 统一内联媒体内容的处理规范，建立临时文件的生命周期管理机制。

## 预防措施

### 短期

- [ ] 添加媒体文件发送的集成测试，覆盖所有支持的平台
- [ ] 实现桥接路由的监控和日志记录
- [ ] 添加消息附件处理的单元测试

### 长期

- [ ] 重构桥接架构，建立统一的消息处理抽象层
- [ ] 实现媒体文件的统一存储和转换服务
- [ ] 建立跨平台功能一致性的自动化测试框架

## 相关文档

- `electron/server.ts` - API 路由和平台检测逻辑
- `electron/channels/discord-bot.ts` - Discord 消息处理和附件下载
- `electron/channels/discord-bridge.ts` - Discord 桥接核心逻辑和媒体发送