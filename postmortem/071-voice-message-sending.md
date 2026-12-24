# Postmortem: 语音消息发送问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-071 |
| **严重级别** | P1 - 高 (功能异常，影响用户体验) |
| **影响范围** | 所有使用语音消息功能的用户 |
| **发生时间** | 2026-02-14 |
| **持续时间** | 约 18 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

语音消息功能出现两个严重问题：

1. **语音消息重复发送**：当 AI 手动生成 TTS 文件并发送时，自动 TTS 系统也会触发，导致用户收到三条相同内容的消息（文件消息 + 语音气泡 + 文本消息）
2. **语音以文件形式发送**：TTS 生成的音频被识别为普通文件而非语音消息，导致在聊天界面中显示为文件图标而不是语音气泡
3. **TTS 设置获取失败**：当用户没有配置任何 API 密钥时，`getTtsSettings()` 返回 null，导致自动语音回复功能完全失效

这些问题严重影响了语音交互的用户体验，特别是在 Telegram 等即时通讯平台中。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-02-14 19:23:40 | 修复 TTS 文件发送和设置回退机制 | `2a995dbc` |
| 2026-02-14 19:41:14 | 修复语音消息重复发送问题 | `1b54f6d2` |

## 根因分析

### 问题 1: 语音消息重复发送

**文件**: `electron/channels/message-bridge.ts`

**问题**：当 AI 通过 Bash 工具调用 `alma tts` 或 `alma send *.wav` 命令发送语音消息后，MessageBridge 没有检测到这种情况，导致自动 TTS 系统仍然会触发，产生重复的语音消息。

```typescript
// 问题代码 - 缺少语音工具调用的检测逻辑
if (toolSentToChat) {
    debugLog('[MessageBridge] AI already sent to chat via tool call, skipping text reply to avoid duplicate');
    return;
}
// 没有对语音工具调用的检测
```

**修复**：添加了语音工具调用检测逻辑，当检测到 AI 已经通过工具发送语音时，标记 `voiceSentByTool` 以阻止重复发送。

```typescript
// 修复代码
// Check if AI already sent voice/audio via Bash (alma tts + alma msg voice / alma send *.wav)
const toolSentVoice = ((msg.parts || []) as any[]).some((p: any) => {
    if (!p.input?.command) return false;
    const cmd = p.input.command as string;
    return cmd.includes('alma tts') || cmd.includes('alma msg voice') || (cmd.includes('alma send') && /\.(wav|ogg|mp3|opus)/.test(cmd));
});
if (toolSentVoice) {
    (gen as any).voiceSentByTool = true;
    debugLog('[MessageBridge] AI already sent voice via Bash tool call, marking voiceSentByTool');
}
```

### 问题 2: TTS 设置获取失败导致功能失效

**文件**: `electron/channels/message-bridge.ts`

**问题**：`getTtsSettings()` 函数只检查用户配置的 API 密钥，当用户没有配置任何 TTS 服务时返回 null，导致本地 Qwen3-TTS 无法被使用。

```typescript
// 问题代码 - 没有本地 TTS 的回退机制
// getTtsSettings() 函数缺少对本地 TTS 的检测
return null; // 当没有 API 密钥时直接返回 null
```

**修复**：添加了对本地 Qwen3-TTS 的检测和回退机制，确保即使没有配置 API 密钥也能使用语音功能。

```typescript
// 修复代码
// Fall back to local Qwen3-TTS (no API key needed)
const fsMod = require('fs') as typeof import('fs');
if (fsMod.existsSync('/Users/me/Projects/qwen3-tts-apple-silicon/tts_cli.py')) {
    return {
        enabled: true,
        provider: 'local',
        apiKey: '',
        voiceId: 'vivian',
    };
}
```

### 问题 3: 提示缓存优化导致上下文错位

**文件**: `electron/server.ts`

**问题**：为了优化提示缓存，将经常变化的动态上下文（日期时间、情感、疲劳状态）从系统提示中分离，但同时也错误地移动了文件记忆上下文和自拍提示，可能导致上下文理解错误。

```typescript
// 问题代码
let systemPrompt = almaSystemPrompt + soulContext + fileMemoryContext + globalConfigPrompt + selfiePrompt + parentThreadPrompt + skillsFirstPrompt;
let dynamicContext = `<reminder>Current DateTime: ${currentDate} ${now.toTimeString().split(' ')[0]} (${userTimezone})</reminder>${emotionPrompt}${fatiguePrompt}`;
```

**修复**：将 `selfiePrompt` 和 `fileMemoryContext` 移动到动态上下文中，避免影响提示缓存效果。

```typescript
// 修复代码
let systemPrompt = almaSystemPrompt + soulContext + globalConfigPrompt + parentThreadPrompt + skillsFirstPrompt;
let dynamicContext = `<reminder>Current DateTime: ${currentDate} ${now.toTimeString().split(' ')[0]} (${userTimezone})</reminder>${emotionPrompt}${fatiguePrompt}${selfiePrompt}${fileMemoryContext}`;
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `2a995dbc` | 修复 TTS 发送为文件而非语音消息，添加本地 TTS 回退机制 |
| `1b54f6d2` | 修复语音消息重复发送，优化提示缓存策略 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能失效** | 高 | 无 API 密钥用户无法使用自动语音回复 |
| **重复消息** | 高 | 用户收到三条相同内容的语音消息 |
| **界面混乱** | 中 | 语音消息显示为文件而非语音气泡 |
| **用户困惑** | 中 | 不清楚为什么会收到重复消息 |

## 经验教训

### 1. 多路径功能需要统一的状态管理

当同一个功能可以通过多个路径触发时（手动工具调用 vs 自动 TTS），必须建立统一的状态管理机制来避免重复执行。

**行动项**: 建立工具调用状态追踪系统，记录所有已执行的操作类型。

### 2. 功能降级和回退机制的重要性

不应该因为用户没有配置高级选项就完全禁用功能，应该提供本地回退方案。

**行动项**: 审查所有依赖外部服务的功能，确保都有本地回退机制。

### 3. 性能优化不应影响功能正确性

在进行提示缓存等性能优化时，需要仔细验证上下文的完整性和正确性。

**行动项**: 为提示缓存优化建立测试用例，确保上下文不丢失。

### 4. 命令检测需要更精确的模式匹配

检测工具调用时，应该使用精确的模式匹配而不是简单的字符串包含判断。

**行动项**: 建立标准化的命令模式匹配库，支持正则表达式和复杂条件。

## 预防措施

### 短期

- [ ] 添加语音消息发送的集成测试，覆盖手动和自动发送场景
- [ ] 为所有外部依赖功能添加本地回退机制检查
- [ ] 建立工具调用状态追踪和去重机制
- [ ] 添加提示缓存优化的回归测试

### 长期

- [ ] 重构语音消息发送架构，统一手动和自动发送路径
- [ ] 实现完整的本地 AI 服务生态系统，减少对外部 API 的依赖
- [ ] 建立性能优化的标准化测试流程
- [ ] 实现智能的消息去重和状态同步机制

## 相关文档

- `electron/channels/message-bridge.ts` - 消息桥接和 TTS 设置管理
- `electron/server.ts` - 服务器端提示处理和缓存优化
- `electron/skills/bundled/voice/SKILL.md` - 语音技能文档和使用指南
- `package.json` - 版本更新记录