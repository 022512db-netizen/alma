# Postmortem: 默认模型验证和图像模型限制

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-059 |
| **严重级别** | P1 - 高严重 (系统配置错误导致功能失效) |
| **影响范围** | 所有新对话创建失败，CLI 和 API 配置异常 |
| **发生时间** | 2026-02-11 17:37 ~ 2026-02-11 18:08 |
| **持续时间** | 约 31 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

系统的默认聊天模型被错误设置为图像生成模型 `nano-banana-pro`，导致所有新对话无法正常创建和运行。问题的根本原因是系统缺乏对默认模型设置的验证机制，允许将专用于图像生成的模型设置为文本对话的默认模型。这导致：

1. **对话功能完全失效**：新用户无法创建有效的文本对话
2. **配置混乱**：CLI 和 Web API 都允许设置不当的模型配置
3. **用户困惑**：图像生成模型被用于文本对话场景
4. **系统不一致**：多个入口点缺乏统一的验证逻辑

这是一个严重的系统可用性问题，直接影响核心聊天功能的正常使用。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-11 17:37 | **问题发现**：恢复默认模型并添加预防规则 | `5a5153b` |
| 02-11 17:39 | **修复验证**：在 CLI 和服务端 API 添加模型验证 | `420f4e4` |
| 02-11 18:08 | **完善修复**：工具层验证和清理死代码 | `38c18e7` |

## 根因分析

### 核心问题：缺乏统一的模型类型验证机制

系统在多个配置入口点都缺乏对默认模型的验证，允许设置不适合文本对话的图像生成模型。

### 问题 1: 自管理技能缺乏约束规则

**文件**: `electron/skills/bundled/self-management/SKILL.md`

**问题**：AI 助手可以通过自管理技能错误地将默认聊天模型更改为图像生成模型，缺乏明确的约束规则。

```markdown
## ⚠️ Golden Rule

**Before changing ANY setting, ALWAYS run `alma config list` first** to see the full current configuration, correct paths, and existing values. Never guess config paths — read them first.
```

**修复**：添加了明确禁止将图像生成模型设为默认聊天模型的规则。

```markdown
## ⚠️ Golden Rules

1. **Before changing ANY setting, ALWAYS run `alma config list` first** to see the full current configuration, correct paths, and existing values. Never guess config paths — read them first.
2. **NEVER change `chat.defaultModel` to an image generation model** (nano-banana, imagen, etc.). Image generation has its own skill — use that instead. The default model must always be a text chat model (e.g., gpt-5.2).
```

### 问题 2: CLI 配置缺乏模型类型验证

**文件**: `bin/alma`

**问题**：命令行工具允许用户设置任意模型作为默认模型，没有验证模型是否适合文本对话。

**修复**：添加了完整的模型验证逻辑，包括 provider 存在性和模型类型检查。

```javascript
// 修复代码
// Validate defaultModel changes — must be a real provider:model and not an image-only model
if ((path === 'chat.defaultModel' || path === 'telegram.defaultModel') && typeof value === 'string' && value.includes(':')) {
    const [providerId, modelId] = value.split(':');
    const providers = await api('GET', '/api/providers');
    const provider = (providers || []).find(p => p.id === providerId);
    if (!provider) {
        console.error(`❌ Provider "${providerId}" not found. Run 'alma providers' to see available providers.`);
        process.exit(1);
    }
    if (!provider.enabled) {
        console.error(`❌ Provider "${provider.name}" is disabled.`);
        process.exit(1);
    }
    // Block image-only models as default chat model
    const imageOnlyPatterns = ['nano-banana', 'imagen', 'image-generation', 'dall-e', 'stable-diffusion'];
    if (imageOnlyPatterns.some(p => modelId.toLowerCase().includes(p))) {
        console.error(`❌ "${modelId}" is an image generation model. Use the image-gen skill for image generation instead of changing the default chat model.`);
        process.exit(1);
    }
}
```

### 问题 3: 服务端 API 缺乏输入验证

**文件**: `electron/server.ts`

**问题**：Web API 端点 `/api/settings` 接受任何模型设置，没有验证默认模型的有效性。

**修复**：在设置保存前添加模型类型验证。

```typescript
// 修复代码
// Validate defaultModel — reject image-only models
const imageModelPatterns = ['nano-banana', 'imagen', 'image-generation', 'dall-e', 'stable-diffusion'];
const modelPaths = [
    { key: 'chat.defaultModel', val: settingsData?.chat?.defaultModel },
    { key: 'telegram.defaultModel', val: settingsData?.telegram?.defaultModel },
];
for (const { key, val } of modelPaths) {
    if (typeof val === 'string' && imageModelPatterns.some(p => val.toLowerCase().includes(p))) {
        return res.status(400).json({
            error: `Cannot set ${key} to an image generation model. Use the image-gen skill instead.`,
        });
    }
}
```

### 问题 4: 工具层缺乏一致性验证

**文件**: `electron/tools/updateSettings.ts`

**问题**：`updateSettings` 工具直接接受任何设置值，没有业务逻辑验证。

**修复**：在工具执行层添加模型类型验证。

```typescript
// 修复代码
// Validate: reject image-only models as defaultModel
if ((path === 'chat.defaultModel' || path === 'telegram.defaultModel') && typeof value === 'string') {
    const imagePatterns = ['nano-banana', 'imagen', 'image-generation', 'dall-e', 'stable-diffusion'];
    if (imagePatterns.some(p => value.toLowerCase().includes(p))) {
        return {
            success: false,
            message: `Cannot set ${path} to an image generation model (${value}). Use the image-gen skill instead.`,
        };
    }
}
```

### 问题 5: 遗留的无用图像意图检测代码

**文件**: `electron/channels/message-bridge.ts`

**问题**：存在大量未使用的图像意图检测代码，增加维护负担并可能引起混淆。

```typescript
// 删除的问题代码
private async detectImageIntent(text: string, imagePaths?: string[]): Promise<boolean> {
    // 72 行复杂的图像意图检测逻辑
}

private async findImageCapableModel(): Promise<string | null> {
    // 20 行查找图像模型的逻辑
}
```

**修复**：完全移除了未使用的 `detectImageIntent()` 和 `findImageCapableModel()` 方法。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `5a5153b` | 恢复默认模型并在自管理技能中添加预防规则 |
| `420f4e4` | 在 CLI 和服务端 API 添加默认模型验证 |
| `38c18e7` | 完善工具层验证并清理无用的图像意图代码 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **核心功能失效** | 严重 | 新对话无法正常创建和运行 |
| **配置混乱** | 高 | 用户可能设置不当的默认模型 |
| **用户体验差** | 中 | 图像模型用于文本对话导致异常行为 |
| **系统不一致** | 中 | 多个配置入口缺乏统一验证 |

## 经验教训

### 1. 多层验证的重要性

在涉及系统核心配置的场景中，必须在所有可能的入口点实施一致的验证逻辑。单点验证容易被绕过或遗漏。

**行动项**: 为所有配置相关的 API、CLI 和工具建立统一的验证框架。

### 2. 模型类型分离和约束

不同用途的 AI 模型应该有明确的分类和使用约束，防止在错误的上下文中使用。

**行动项**: 建立完整的模型能力和适用场景的元数据系统。

### 3. 自动化测试覆盖配置场景

配置错误往往在集成测试中才能发现，需要完善的端到端测试覆盖。

**行动项**: 添加配置验证的自动化测试，包括边界条件和错误输入。

### 4. 代码清理的必要性

无用代码不仅增加维护负担，还可能引起设计混淆和错误假设。

**行动项**: 定期进行代码审计，移除无用的函数和逻辑。

## 预防措施

### 短期

- [ ] 为所有模型配置相关的测试用例添加自动化测试
- [ ] 审查其他配置项是否存在类似的验证缺失
- [ ] 建立配置变更的 Code Review 检查清单

### 长期

- [ ] 实现统一的配置验证中间件框架
- [ ] 建立模型能力和适用场景的元数据管理系统
- [ ] 实现配置变更的审计日志和回滚机制
- [ ] 添加配置健康检查的定期任务

## 架构建议

### 推荐的配置验证模式

```
配置请求
    │
    ├─ 统一验证中间件
    │       │
    │       ├─ 语法验证
    │       ├─ 业务规则验证
    │       └─ 依赖关系验证
    │
    ├─ 具体处理器 (API/CLI/Tool)
    │       │
    │       └─ 应用配置变更
    │
    └─ 审计日志记录
```

## 相关文档

- `electron/skills/bundled/self-management/SKILL.md` - 自管理技能约束规则
- `bin/alma` - CLI 配置验证逻辑
- `electron/server.ts` - 服务端配置 API 验证
- `electron/tools/updateSettings.ts` - 工具层配置验证
- `electron/channels/message-bridge.ts` - 清理的图像意图检测代码