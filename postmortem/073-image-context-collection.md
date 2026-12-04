# Postmortem: 图像处理和上下文收集功能

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-073 |
| **严重级别** | P2 - 中等 (功能错误导致用户体验问题) |
| **影响范围** | 所有使用 Telegram 群组图像功能和命令行 --reference 参数的用户 |
| **发生时间** | 2026-02-15 |
| **持续时间** | 约 5 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

系统在处理图像引用和上下文收集时存在两个关键问题：

1. **跨群组图像污染**：命令行 `--reference` 参数指定特定图像文件时，系统错误地扫描整个媒体目录并选择最后 3 个字母序文件，导致完全不同群组的图像（如其他人的贴纸）出现在当前对话中
2. **群组图像上下文缺失**：Telegram 群组中用户发送照片后紧接着发送文本消息时，AI 无法"看到"刚发送的参考照片，导致无法理解图像相关的指令

这些问题严重影响了 AI 的视觉理解能力和用户隐私，可能导致错误的图像关联和上下文混乱。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-02-15 22:46:05 | 修复引用图像加载逻辑，防止跨群组污染 | `2e291fa3` |
| 2026-02-15 22:51:25 | 添加群组近期图像上下文收集功能 | `458f317c` |

## 根因分析

### 问题 1: 引用图像加载扫描整个目录导致跨群组污染

**文件**: `bin/alma`

**问题**：当用户通过 `--reference /path/to/group/media/specific.jpg` 指定特定图像文件时，系统错误地提取目录路径并扫描整个媒体目录，选择最后 3 个字母序文件。由于媒体目录被所有群组共享，这导致了严重的跨群组图像污染。

```javascript
// 问题代码
const refIdx = args.indexOf('--reference');
const referenceImages = [];
if (refIdx !== -1 && args[refIdx + 1]) {
    const refPath = args[refIdx + 1];
    if (_fs.existsSync(refPath)) {
        const refDir = _path.dirname(refPath);  // 错误：提取目录路径
        // 错误：扫描整个目录而不是加载指定文件
        const allRefs = _fs
            .readdirSync(refDir)
            .filter(f => /\.(jpg|jpeg|png|gif)$/i.test(f))
            .sort()
            .slice(-3); // 选择最后3个文件，可能来自其他群组
```

**修复**：只加载用户明确指定的文件，支持多个 `--reference` 参数。

```javascript
// 修复代码
const referenceImages = [];
for (let ri = 0; ri < args.length; ri++) {
    if (args[ri] === '--reference' && args[ri + 1]) {
        const refPath = args[ri + 1];
        ri++; // skip the path arg
        if (_fs.existsSync(refPath)) {
            try {
                const imgData = _fs.readFileSync(refPath);  // 直接读取指定文件
                const ext = refPath.toLowerCase();
                const mime = ext.endsWith('.png') ? 'image/png' : ext.endsWith('.gif') ? 'image/gif' : 'image/jpeg';
                referenceImages.push({ inlineData: { mimeType: mime, data: imgData.toString('base64') } });
            } catch {
                console.error(`⚠️ Failed to read reference: ${refPath}`);
            }
        } else {
            console.error(`⚠️ Reference image not found: ${refPath}`);
        }
    }
}
```

### 问题 2: 群组图像上下文收集缺失

**文件**: `electron/channels/telegram-bot.ts`

**问题**：在 Telegram 群组中，用户经常先发送照片，然后发送文本指令（常见使用模式）。但是系统只会处理回复消息中的图片，无法收集最近发送的图片作为上下文，导致 AI 无法理解图像相关的指令。

**修复**：添加 `collectRecentGroupImages` 方法，在处理定向消息时收集 60 秒内的近期图片。

```typescript
// 修复代码
private collectRecentGroupImages(chatId: number, windowMs: number): string[] {
    const mediaDir = path.join(os.homedir(), '.config', 'alma', 'groups', 'media');
    if (!fs.existsSync(mediaDir)) return [];
    const now = Date.now();
    const prefix = `${chatId}_photo_`;  // 按群组 ID 过滤
    try {
        const files = fs.readdirSync(mediaDir).filter(f => f.startsWith(prefix) && /\.(jpg|jpeg|png)$/i.test(f));
        const recent: string[] = [];
        for (const f of files) {
            // 从文件名提取时间戳: {chatId}_photo_{timestamp}.jpg
            const match = f.match(/_photo_(\d+)\./);
            if (match) {
                const ts = parseInt(match[1], 10);
                if (now - ts <= windowMs) {  // 60秒时间窗口
                    recent.push(path.join(mediaDir, f));
                }
            }
        }
        recent.sort();
        return recent.slice(-5);  // 限制最多5张最新图片
    } catch {
        return [];
    }
}
```

**集成到消息处理**：

```typescript
// 修复代码 - 在定向消息处理中集成图像上下文收集
const recentImages = this.collectRecentGroupImages(chatId, 60_000);
const allImgs = [...(replyPhotoPath ? [replyPhotoPath] : []), ...recentImages];
this.onMessage(chatId, userId, prefixedText, username, messageId, undefined, allImgs.length > 0 ? allImgs : undefined);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `2e291fa3` | 修复引用图像加载逻辑，只读取指定文件而非扫描目录 |
| `458f317c` | 添加群组近期图像上下文收集，支持图片+文本的交互模式 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **隐私泄露** | 高 | 其他群组的图像可能出现在当前对话中 |
| **功能缺失** | 中 | AI 无法看到群组中刚发送的参考图片 |
| **用户困惑** | 中 | 收到与当前上下文无关的图像引用 |
| **体验问题** | 低 | 需要手动指定每个引用图像 |

## 经验教训

### 1. 避免基于路径操作的隐式行为

系统不应该基于用户提供的文件路径进行隐式的目录扫描。当用户指定具体文件时，应该精确处理该文件，而不是推断用户的意图。

**行动项**: 建立文件处理规范，明确区分文件路径和目录路径的处理逻辑。

### 2. 考虑用户交互的时序模式

在设计功能时需要考虑用户的自然交互模式。在群组聊天中，"发图片→发文本指令"是常见模式，系统应该支持这种时序关联。

**行动项**: 分析用户交互日志，识别常见的交互模式并在设计中考虑。

### 3. 文件命名约定的重要性

良好的文件命名约定（如 `{chatId}_photo_{timestamp}.jpg`）可以帮助系统正确识别和过滤相关文件，避免跨上下文污染。

**行动项**: 制定统一的媒体文件命名和组织规范。

## 预防措施

### 短期

- [ ] 添加引用图像处理的单元测试
- [ ] 审查所有基于路径操作的文件处理逻辑
- [ ] 添加跨群组数据隔离的验证检查

### 长期

- [ ] 实现更完善的媒体文件管理系统，支持元数据索引
- [ ] 设计图像上下文的自动关联机制
- [ ] 建立用户交互模式的分析和优化流程

## 相关文档

- `bin/alma` - 命令行接口，引用图像处理逻辑
- `electron/channels/telegram-bot.ts` - Telegram 机器人消息处理和图像上下文收集