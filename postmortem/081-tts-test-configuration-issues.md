# Postmortem: TTS测试功能配置错误

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-081 |
| **严重级别** | P2 - 中等 (功能不可用) |
| **影响范围** | 所有尝试测试TTS语音功能的用户 |
| **发生时间** | 2026-02-21 ~ 2026-02-22 |
| **持续时间** | 约 5 小时 |
| **修复 Commits** | 2 个 |

## 事故描述

TTS（文本转语音）测试功能出现两个关键配置错误，导致用户无法正常测试语音合成功能：

1. **服务引用错误**：TTS测试端点引用了不存在的 `settingsService` 对象，导致抛出 "Cannot read properties of undefined (reading 'getSettings')" 错误
2. **超时配置不当**：首次加载2.2GB模型文件需要超过30秒，但超时设置仅为30秒，导致 `spawnSync ETIMEDOUT` 错误

这些问题完全阻断了TTS测试功能的使用，用户无法验证语音合成配置是否正确。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-21 23:31 | 修复未定义的 settingsService 引用错误 | `871d573e` |
| 02-22 04:18 | 修复TTS测试超时问题，从30秒增加到120秒 | `7bcb19a8` |

## 根因分析

### 问题 1: 错误的服务对象引用

**文件**: `electron/server.ts`

**问题**：TTS测试端点尝试访问 `this.settingsService.getSettings()`，但 `APIServer` 类中并不存在 `settingsService` 属性，导致运行时错误。

```typescript
// 问题代码
const settings = this.settingsService.getSettings();
```

**修复**：使用正确的 `databaseService` 对象获取设置信息。

```typescript
// 修复代码
const settings = databaseService.getSettings();
```

这是一个典型的**复制粘贴错误**或**重构遗留问题**，开发者可能从其他具有 `settingsService` 的类中复制了代码，但没有正确适配到当前的 `APIServer` 类结构。

### 问题 2: 模型加载超时配置过短

**文件**: `electron/server.ts`

**问题**：TTS模型首次加载时需要下载和初始化2.2GB的模型文件，但 `execSync` 的超时设置仅为30秒，远低于实际需要的时间。

```typescript
// 问题代码
execSync(`${python} ${script} --text ${JSON.stringify(text)} --voice ${voiceId} --output ${outputPath}`, {
    timeout: 30000,
    encoding: 'utf-8',
    env: proxyEnv,
});
```

**修复**：将超时时间增加到120秒，为大型模型加载提供充足时间。

```typescript
// 修复代码
execSync(`${python} ${script} --text ${JSON.stringify(text)} --voice ${voiceId} --output ${outputPath}`, {
    timeout: 120000,
    encoding: 'utf-8',
    env: proxyEnv,
});
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `871d573e` | 修复 TTS 测试端点中未定义的 settingsService 引用错误 |
| `7bcb19a8` | 将 TTS 测试超时从 30 秒增加到 120 秒 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全不可用** | 高 | TTS测试功能因运行时错误完全无法使用 |
| **首次使用体验差** | 中 | 新用户首次测试TTS时遇到超时错误 |
| **配置验证受阻** | 中 | 用户无法验证TTS语音配置是否正确 |
| **开发调试困难** | 低 | 开发人员难以测试TTS功能的正确性 |

## 经验教训

### 1. 服务对象引用需要严格验证

在使用服务对象时，必须确保引用的对象在当前上下文中确实存在。这种错误通常由重构不完整或复制代码时未适配目标环境造成。

**行动项**: 添加 TypeScript 严格模式检查，确保所有属性访问都经过类型验证。

### 2. 超时配置应基于实际性能测试

设置操作超时时间时，应该基于不同环境下的实际测试数据，特别是首次运行、网络条件差、硬件性能低等最坏情况。

**行动项**: 建立性能基准测试，为各类操作设定合理的超时配置。

### 3. 错误处理和用户反馈机制不足

当前的错误处理没有为用户提供明确的错误信息和解决方案，特别是对于模型加载这类耗时操作。

**行动项**: 改进错误处理，为长时间运行的操作提供进度指示和更友好的错误信息。

## 预防措施

### 短期

- [ ] 为 TTS 测试端点添加集成测试用例
- [ ] 审查所有 API 端点的服务对象引用正确性  
- [ ] 为所有耗时操作设定合理的超时配置
- [ ] 添加 TTS 功能的端到端测试

### 长期

- [ ] 实现依赖注入模式，避免直接访问全局服务对象
- [ ] 建立自动化性能测试流水线，定期验证操作超时配置
- [ ] 设计更好的错误处理和用户反馈机制
- [ ] 为大型模型加载实现异步处理和进度指示

## 相关文档

- `electron/server.ts` - API服务器主文件，包含TTS测试端点实现