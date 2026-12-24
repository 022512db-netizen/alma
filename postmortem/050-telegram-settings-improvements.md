# Postmortem: Telegram设置界面优化

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-050 |
| **严重级别** | P2 - 中等 (用户体验和功能问题) |
| **影响范围** | 所有使用Telegram集成功能的用户 |
| **发生时间** | 2026-02-09 |
| **持续时间** | 约 22 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

Telegram设置界面存在多个用户体验和功能问题，主要包括：

1. **外部链接无法打开**：@BotFather链接使用了错误的打开方式，在Electron环境中无法正常工作
2. **模型选择界面落后**：默认模型选择使用基础下拉框，缺少搜索、模型能力显示等高级功能
3. **语音测试无反馈**：TTS测试按钮没有实际播放音频，用户无法验证配置效果
4. **平台信息硬编码**：系统提示中硬编码"macOS"，在其他操作系统上显示错误信息
5. **生成卡死问题**：Telegram消息生成过程中出现异常时可能导致系统卡死

这些问题严重影响了用户配置和使用Telegram集成功能的体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-02-09 19:32:23 | 修复BotFather链接在Electron中无法打开问题 | `6a4957e` |
| 2026-02-09 19:37:49 | 增强Telegram功能：默认模型、截图工具、侧栏同步、崩溃修复 | `e2e9262` |
| 2026-02-09 19:54:21 | 替换基础模型选择器为高级组合框组件 | `adee390` |

## 根因分析

### 问题 1: Electron环境下外部链接处理错误

**文件**: `src/components/settings/TelegramSettings.tsx`

**问题**：使用标准的HTML `target="_blank"` 属性在Electron应用中无法正确打开外部链接，这是Electron安全策略的限制。

```typescript
// 问题代码
<a href="https://t.me/BotFather" target="_blank" rel="noopener noreferrer" className="text-blue-500 hover:underline">
    @BotFather
</a>
```

**修复**：使用Electron提供的 `window.systemFile?.openExternal()` API在默认浏览器中打开链接。

```typescript
// 修复代码
<a href="#" onClick={(e) => { e.preventDefault(); window.systemFile?.openExternal('https://t.me/BotFather'); }} className="text-blue-500 hover:underline">
    @BotFather
</a>
```

### 问题 2: 消息生成流程异常处理不完善

**文件**: `electron/channels/message-bridge.ts`

**问题**：生成完成处理函数缺少异常捕获和资源清理保障，当TTS或消息发送失败时可能导致活动生成状态无法清理。

```typescript
// 问题代码
gen.completed = true;
gen.stopTyping?.();
setPendingReactionCallback(null);
// ... 可能抛出异常的操作
await this.bot?.sendMessage(gen.chatId, text);
this.activeGenerations.delete(data.threadId);
```

**修复**：使用 try/finally 结构确保状态清理，并为所有发送操作添加错误捕获。

```typescript
// 修复代码
try {
    gen.completed = true;
    gen.stopTyping?.();
    setPendingReactionCallback(null);
    // ... 处理逻辑
    await this.bot?.sendMessage(gen.chatId, text).catch(() => {});
} catch (err) {
    debugLog('[MessageBridge] handleGenerationCompleted error:', err instanceof Error ? err.message : err);
} finally {
    this.activeGenerations.delete(data.threadId);
}
```

### 问题 3: 平台信息硬编码导致跨平台显示错误

**文件**: `electron/channels/message-bridge.ts`

**问题**：系统提示消息中硬编码了"macOS"，在Windows或Linux系统上会显示错误的平台信息。

```typescript
// 问题代码
const platformHint = `[System: The user is chatting with you via Telegram (username: @${username || 'unknown'}). But remember — you live on the user's macOS computer, not inside Telegram. Telegram is just the communication channel...]`;
```

**修复**：动态检测操作系统平台并显示正确的系统名称。

```typescript
// 修复代码
const osName = process.platform === 'darwin' ? 'macOS' : process.platform === 'win32' ? 'Windows' : 'Linux';
const platformHint = `[System: The user is chatting with you via Telegram (username: @${username || 'unknown'}). But remember — you live on the user's ${osName} computer, not inside Telegram...]`;
```

### 问题 4: TTS测试功能缺失音频播放

**文件**: `src/components/settings/TTSSettings.tsx`

**问题**：TTS测试按钮只验证API调用成功，但不播放生成的音频，用户无法验证实际语音效果。

```typescript
// 问题代码
if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
setTestResult('success'); // 仅设置成功状态，未播放音频
```

**修复**：获取音频数据并使用Web Audio API播放，让用户能听到实际效果。

```typescript
// 修复代码
const blob = await resp.blob();
const url = URL.createObjectURL(blob);
const audio = new Audio(url);
audio.onended = () => URL.revokeObjectURL(url);
await audio.play();
setTestResult('success');
```

### 问题 5: 模型选择组件功能不足

**文件**: `src/components/settings/TelegramSettings.tsx`

**问题**：使用基础的Select组件选择模型，缺少搜索功能、模型能力标识等现代化特性。

```typescript
// 问题代码
<Select value={telegram.defaultModel || ''} onValueChange={value => updateTelegram({ defaultModel: value })}>
    <SelectTrigger>
        <SelectValue placeholder="Select a model..." />
    </SelectTrigger>
    <SelectContent>
        {modelOptions.map(opt => (
            <SelectItem key={opt.value} value={opt.value}>
                <span className="flex items-center gap-2">
                    <ProviderLogo providerType={opt.providerType} className="size-4" />
                    <span className="font-mono text-sm">{opt.label}</span>
                </span>
            </SelectItem>
        ))}
    </SelectContent>
</Select>
```

**修复**：替换为功能丰富的SafePromptInputModelCombobox组件，支持搜索和能力显示。

```typescript
// 修复代码
<SafePromptInputModelCombobox
    value={telegram.defaultModel || settings.chat?.defaultModel || ''}
    onValueChange={value => updateTelegram({ defaultModel: value })}
    models={modelOptions}
    placeholder="Select a model..."
    showLabel
    className="h-9 rounded-md border border-input bg-transparent !px-3 text-sm hover:!bg-transparent"
/>
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `6a4957e` | 修复BotFather链接在默认浏览器中打开问题 |
| `e2e9262` | Telegram功能增强：默认模型、截图工具、侧栏同步、崩溃修复 |
| `adee390` | 将默认模型选择器替换为模型组合框组件 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能无法使用** | 高 | @BotFather链接无法打开，用户无法获取机器人令牌 |
| **系统不稳定** | 高 | 消息生成异常可能导致Telegram功能卡死 |
| **配置体验差** | 中 | TTS测试无音频反馈，模型选择界面落后 |
| **信息错误** | 中 | 非macOS用户看到错误的平台提示信息 |
| **语音标签错误** | 低 | "Chinese Male"实际是女声，造成用户困惑 |

## 经验教训

### 1. Electron应用需要特殊的外部链接处理

在Electron环境中，标准的HTML链接属性（`target="_blank"`）不能正常工作，必须使用Electron提供的API。这是Electron安全模型的一部分。

**行动项**: 建立Electron应用开发规范，明确外部链接处理方式，并添加ESLint规则检测错误用法。

### 2. 异步操作必须有完善的异常处理和资源清理

长时间运行的异步操作（如TTS、消息发送）必须使用try/finally结构确保资源清理，防止状态泄漏导致的系统不稳定。

**行动项**: 制定异步操作错误处理标准，所有关键异步操作都必须包含完整的异常捕获和资源清理逻辑。

### 3. 避免硬编码平台相关信息

跨平台应用中任何平台相关的信息都应该动态检测，硬编码会导致在其他平台上显示错误信息。

**行动项**: 审查代码库中的硬编码平台信息，建立平台检测工具库。

### 4. 用户反馈功能需要完整实现

测试功能不仅要验证API调用成功，还要提供实际的用户体验反馈（如播放音频），这样用户才能验证配置是否正确。

**行动项**: 建立测试功能设计规范，确保所有测试功能都提供完整的用户反馈。

## 预防措施

### 短期

- [ ] 添加Electron外部链接处理的ESLint规则
- [ ] 审查所有异步操作的错误处理和资源清理
- [ ] 检查代码库中的硬编码平台信息
- [ ] 验证所有测试功能的用户反馈完整性

### 长期

- [ ] 建立Electron应用开发最佳实践文档
- [ ] 实现统一的平台信息管理服务
- [ ] 开发自动化测试覆盖跨平台场景
- [ ] 建立组件升级和重构的统一流程

## 相关文档

- `src/components/settings/TelegramSettings.tsx` - Telegram设置界面主要修改
- `src/components/settings/TTSSettings.tsx` - TTS测试功能改进
- `electron/channels/message-bridge.ts` - 消息桥接和异常处理
- `electron/tools/createThread.ts` - 线程创建广播
- `electron/tools/deleteThread.ts` - 线程删除广播
- `electron/tools/screenshot.ts` - 新增截图工具
- `electron/server.ts` - 服务器端广播设置