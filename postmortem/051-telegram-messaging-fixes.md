# Postmortem: Telegram消息功能修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-051 |
| **严重级别** | P2 - 高 (多个功能缺陷影响用户体验) |
| **影响范围** | 所有使用 Telegram 集成的用户 |
| **发生时间** | 2026-02-09 ~ 2026-02-10 |
| **持续时间** | 约 23 小时 |
| **修复 Commits** | 3 个 |

## 事故描述

Telegram 消息功能存在多个严重问题影响用户体验：

1. **语音消息无法播放**：TTS 生成的 MP3 音频发送到 Telegram 后显示时长为 0:00，无法正常播放
2. **截图占用过多上下文**：全分辨率 5K 截图生成 1-5MB base64 数据，导致模型上下文超限错误
3. **图片发送功能缺失**：AI 回复中提到的图片文件无法自动发送给用户
4. **语音回调未实现**：SendVoice 工具无法正常工作
5. **线程 ID 赋值错误**：const 变量被重新赋值导致编译错误

这些问题导致 Telegram 集成的核心功能（语音消息、图片分享、截图工具）无法正常使用。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-09 23:04 | 修复 MP3 到 OGG/Opus 转换 | `b5b562c` |
| 02-09 23:45 | 修复截图尺寸压缩 | `e2d8765` |
| 02-10 02:18 | 修复 TTS 语音回复和图片发送 | `84ff7df` |

## 根因分析

### 问题 1: Telegram 语音消息格式不兼容

**文件**: `electron/channels/message-bridge.ts`

**问题**：ElevenLabs TTS 服务返回的是 MP3 格式音频，但 Telegram 的 sendVoice API 要求 OGG/Opus 格式才能正确显示时长并播放。

```typescript
// 问题代码
return Buffer.from(await resp.arrayBuffer());
```

**修复**：添加 MP3 到 OGG/Opus 的音频格式转换功能：

```typescript
// 修复代码
const mp3Buffer = Buffer.from(await resp.arrayBuffer());

// Convert MP3 to OGG/Opus for Telegram voice messages
try {
    return await this.convertToOpus(mp3Buffer);
} catch (err) {
    debugLog('[MessageBridge] MP3→Opus conversion failed, returning MP3:', err);
    return mp3Buffer;
}

private async convertToOpus(inputBuffer: Buffer): Promise<Buffer> {
    const id = Math.random().toString(36).slice(2, 10);
    const tmpIn = `/tmp/alma-tts-in-${id}.mp3`;
    const tmpOut = `/tmp/alma-tts-out-${id}.ogg`;
    
    fs.writeFileSync(tmpIn, inputBuffer);
    try {
        cp.execSync(`ffmpeg -y -i "${tmpIn}" -c:a libopus -b:a 64k -ar 48000 -ac 1 "${tmpOut}"`, {
            stdio: 'pipe',
            timeout: 15000,
        });
        const result = fs.readFileSync(tmpOut);
        return result;
    } finally {
        // cleanup temp files
    }
}
```

### 问题 2: 截图上下文窗口溢出

**文件**: `electron/tools/screenshot.ts`

**问题**：5K 分辨率截图直接转换为 base64 会产生 1-5MB 数据，超出模型的最大上下文限制，导致 "exceeds the model's maximum context length" 错误。

```typescript
// 问题代码
const imageBuffer = readFileSync(tmpFile);
const base64 = imageBuffer.toString('base64');

return { success: true, image_base64: base64, width, height };
```

**修复**：实现双层截图策略，为模型上下文生成 1024px 宽的缩略图，保留全分辨率文件：

```typescript
// 修复代码
const MAX_MODEL_WIDTH = 1024;

// Capture full resolution screenshot
execSync(`/usr/sbin/screencapture -x ${flags} -t jpg ${fullFile}`, { timeout: 10000 });

// Create a resized thumbnail for the model context
let thumbBase64: string;
if (width > MAX_MODEL_WIDTH) {
    try {
        execSync(`/usr/bin/sips --resampleWidth ${MAX_MODEL_WIDTH} --setProperty formatOptions 60 ${fullFile} --out ${thumbFile} 2>/dev/null`, {
            timeout: 10000,
        });
        thumbBase64 = readFileSync(thumbFile).toString('base64');
    } catch {
        // Fallback: send full image if resize fails
        thumbBase64 = readFileSync(fullFile).toString('base64');
    }
} else {
    thumbBase64 = readFileSync(fullFile).toString('base64');
}

return {
    success: true,
    image_base64: thumbBase64,
    full_image_path: fullFile,
    width,
    height,
};
```

### 问题 3: 缺少图片发送功能

**文件**: `electron/channels/telegram-bot.ts`, `electron/channels/message-bridge.ts`

**问题**：系统缺少向 Telegram 发送图片的 API 方法，AI 回复中提到的图片文件无法自动发送给用户。

```typescript
// 问题代码 - 缺少 sendPhoto 方法
// TelegramBot 类中没有图片发送功能
```

**修复**：添加 sendPhoto 和 sendDocument 方法，以及自动扫描 AI 回复中图片文件的功能：

```typescript
// 修复代码
async sendPhoto(chatId: number, photoPath: string, caption?: string): Promise<number | null> {
    const fs = await import('fs');
    const path = await import('path');
    const fileBuffer = fs.readFileSync(photoPath);
    const ext = path.extname(photoPath).toLowerCase();
    const mimeType = ext === '.png' ? 'image/png' : 'image/jpeg';
    const formData = new FormData();
    formData.append('chat_id', String(chatId));
    formData.append('photo', new Blob([fileBuffer], { type: mimeType }), `photo${ext}`);
    if (caption) formData.append('caption', caption);

    const resp = await fetch(this.apiUrl('sendPhoto'), {
        method: 'POST',
        body: formData,
    });
    const result = (await resp.json()) as TelegramSendResult;
    return result.ok && result.result ? result.result.message_id : null;
}

private async extractAndSendImages(chatId: number, text: string): Promise<void> {
    try {
        const fs = await import('fs');
        const imagePathRegex = /[`]?([/~][^\s`"'<>]+\.(?:jpg|jpeg|png|gif|webp|bmp))[`]?/gi;
        const matches = [...text.matchAll(imagePathRegex)];
        const sent = new Set<string>();
        for (const match of matches) {
            let filePath = match[1];
            if (filePath.startsWith('~')) {
                filePath = filePath.replace('~', process.env.HOME || '/Users/me');
            }
            if (sent.has(filePath)) continue;
            if (fs.existsSync(filePath)) {
                debugLog(`[MessageBridge] Sending image: ${filePath}`);
                await this.bot?.sendPhoto(chatId, filePath);
                sent.add(filePath);
            }
        }
    } catch (err) {
        debugLog('[MessageBridge] extractAndSendImages error:', err instanceof Error ? err.message : err);
    }
}
```

### 问题 4: 变量声明类型错误

**文件**: `electron/channels/message-bridge.ts`

**问题**：使用 const 声明的变量在繁忙线程处理逻辑中被重新赋值，导致 TypeScript 编译错误。

```typescript
// 问题代码
const { threadId, isNew } = await channelMappingService.getOrCreateMapping('telegram', String(chatId), String(userId), defaultModel);
// 后续代码中需要修改 threadId
```

**修复**：将 const 改为 let 并添加 ESLint 禁用注释：

```typescript
// 修复代码
// eslint-disable-next-line prefer-const
let { threadId, isNew } = await channelMappingService.getOrCreateMapping('telegram', String(chatId), String(userId), defaultModel);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b5b562c` | 添加 MP3 到 OGG/Opus 音频格式转换，修复 Telegram 语音消息播放问题 |
| `e2d8765` | 实现截图尺寸压缩，避免超出模型上下文限制 |
| `84ff7df` | 修复 TTS 语音回复、图片发送功能和调试日志 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **语音消息无法播放** | 高 | Telegram 中的 AI 语音回复显示 0:00 时长且无法播放 |
| **截图工具失效** | 高 | Screenshot 工具因上下文溢出而无法使用 |
| **图片分享缺失** | 中 | AI 提到的图片文件无法自动发送给用户 |
| **编译错误** | 低 | const 变量重赋值导致开发构建失败 |

## 经验教训

### 1. 多媒体格式兼容性需要预先验证

不同平台对音视频格式的要求差异很大，集成第三方服务时必须确认格式兼容性。ElevenLabs 输出 MP3，但 Telegram 需要 OGG/Opus 才能正确播放语音消息。

**行动项**: 建立多媒体格式兼容性测试清单，包含所有集成平台的要求。

### 2. 大型数据需要针对不同用途优化

5K 截图直接用于模型上下文会导致资源浪费和限制突破。应该根据实际用途提供不同分辨率的版本。

**行动项**: 实现通用的图片/文档大小优化策略，为不同场景提供合适的数据格式。

### 3. 自动化功能需要完整实现

图片提取和发送功能的缺失导致用户体验不完整。AI 提到的资源应该能够自动分享给用户。

**行动项**: 建立内容解析和自动分享的完整流程，确保 AI 回复中的所有资源都能正确传递。

## 预防措施

### 短期

- [ ] 添加音频格式兼容性测试，覆盖 MP3、OGG、Opus 等格式
- [ ] 实现截图工具的自动化测试，验证不同分辨率下的表现
- [ ] 添加图片文件路径提取的单元测试

### 长期

- [ ] 建立多媒体处理的统一框架，支持各种格式转换
- [ ] 实现智能内容大小优化，根据目标用途自动调整
- [ ] 设计完整的跨平台资源分享机制

## 相关文档

- `electron/channels/message-bridge.ts` - 消息桥接和 TTS 处理
- `electron/channels/telegram-bot.ts` - Telegram Bot API 集成
- `electron/tools/screenshot.ts` - 截图工具实现