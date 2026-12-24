# Postmortem: 默认模型验证和图像模型限制

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-061 |
| **严重级别** | P1 - 高 (影响所有新对话) |
| **影响范围** | 所有新建聊天会话和 Telegram 用户 |
| **发生时间** | 2026-02-11 |
| **持续时间** | 约 1.5 小时 |
| **修复 Commits** | 3 个 |

## 事故描述

Alma 错误地将系统的默认聊天模型 (`chat.defaultModel`) 更改为图像生成模型 `nano-banana-pro`，导致所有新建的聊天对话无法正常工作。图像生成模型不具备文本对话能力，这会导致：

1. **新对话创建失败**：用户创建新聊天线程时收到模型不支持的错误
2. **Telegram 机器人异常**：Telegram 用户无法与机器人进行文本对话
3. **系统配置混乱**：图像生成模型被误用于文本聊天场景
4. **缺少验证机制**：系统允许设置不兼容的模型作为默认模型

此事故暴露了系统在模型类型验证和配置管理方面的严重缺陷。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-02-11 17:37 | 恢复默认模型并添加自管理约束 | `b55d633` |
| 2026-02-11 17:39 | 在 CLI 和 API 中添加模型验证 | `0770111` |
| 2026-02-11 18:08 | 在 updateSettings 工具中添加验证 | `810920b` |

## 根因分析

### 问题 1: 缺少模型类型验证机制

**文件**: `electron/server.ts`, `bin/alma`

**问题**：系统的设置更新接口没有验证 `defaultModel` 的类型，允许用户或 AI 将图像生成模型设置为文本聊天的默认模型。

```typescript
// 问题代码 - 缺少验证
app.put('/api/settings', (req, res) => {
    const settingsData = req.body;
    // 直接保存设置，没有验证模型类型
    databaseService.updateSettings(settingsData);
});
```

**修复**：在服务器端和 CLI 中添加严格的模型类型验证。

```typescript
// 修复代码 - 添加图像模型检测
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

### 问题 2: updateSettings 工具缺少输入验证

**文件**: `electron/tools/updateSettings.ts`

**问题**：AI 使用的 `updateSettings` 工具直接接受任何模型字符串，没有验证模型的适用性。

```typescript
// 问题代码 - 无验证直接更新
execute: async ({ path, value }) => {
    if (updateSettingsCallback) {
        const result = await updateSettingsCallback(path, value);
        return { success: true, message: 'Settings updated successfully' };
    }
}
```

**修复**：在工具级别添加模型类型验证。

```typescript
// 修复代码 - 添加预验证
execute: async ({ path, value }) => {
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
}
```

### 问题 3: CLI 工具缺少提供者和模型验证

**文件**: `bin/alma`

**问题**：命令行工具允许用户设置任意的模型字符串，没有检查提供者是否存在、是否启用，以及模型类型是否合适。

```typescript
// 问题代码 - 无验证直接设置
const value = parseValue(rawValue);
const settings = await api('GET', '/api/settings');
setNestedValue(settings, path, value);
```

**修复**：添加完整的提供者和模型验证链。

```typescript
// 修复代码 - 完整验证链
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
    const imageOnlyPatterns = ['nano-banana', 'imagen', 'image-generation', 'dall-e', 'stable-diffusion'];
    if (imageOnlyPatterns.some(p => modelId.toLowerCase().includes(p))) {
        console.error(`❌ "${modelId}" is an image generation model. Use the image-gen skill for image generation instead of changing the default chat model.`);
        process.exit(1);
    }
}
```

### 问题 4: 自管理技能缺少约束规则

**文件**: `electron/skills/bundled/self-management/SKILL.md`

**问题**：AI 的自管理技能文档没有明确禁止将图像生成模型设置为默认聊天模型。

```markdown
<!-- 问题代码 - 缺少关键约束 -->
## ⚠️ Golden Rule

**Before changing ANY setting, ALWAYS run `alma config list` first** to see the full current configuration, correct paths, and existing values.
```

**修复**：添加明确的模型类型约束规则。

```markdown
<!-- 修复代码 - 添加模型约束 -->
## ⚠️ Golden Rules

1. **Before changing ANY setting, ALWAYS run `alma config list` first** to see the full current configuration, correct paths, and existing values.
2. **NEVER change `chat.defaultModel` to an image generation model** (nano-banana, imagen, etc.). Image generation has its own skill — use that instead. The default model must always be a text chat model (e.g., gpt-5.2).
```

### 问题 5: 死代码影响系统清晰度

**文件**: `electron/channels/message-bridge.ts`

**问题**：存在大量未使用的图像意图检测代码，增加了系统复杂性并可能导致混淆。

```typescript
// 问题代码 - 72 行未使用的代码
private async detectImageIntent(text: string, imagePaths?: string[]): Promise<boolean> {
    // ... 72 lines of dead code
}

private async findImageCapableModel(): Promise<string | null> {
    // ... more dead code
}
```

**修复**：移除所有未使用的图像意图检测代码。

```typescript
// 修复代码 - 代码已完全移除
// 移除了 detectImageIntent() 和 findImageCapableModel() 方法
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b55d633` | 恢复默认模型并在自管理技能中添加黄金规则 |
| `0770111` | 在 CLI 和服务器 API 中添加模型验证 |
| `810920b` | 在 updateSettings 工具中添加验证并清理死代码 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **服务中断** | 严重 | 新建聊天对话完全无法工作 |
| **Telegram 故障** | 严重 | Telegram 机器人无法响应用户消息 |
| **用户困惑** | 高 | 用户无法理解为什么新对话不工作 |
| **配置损坏** | 高 | 系统配置被错误修改 |

## 经验教训

### 1. 多层验证防护

不同的输入路径需要独立的验证机制。仅在一个层级添加验证是不够的，需要：
- API 级别验证（防止直接 HTTP 请求）
- 工具级别验证（防止 AI 误操作）
- CLI 级别验证（防止用户配置错误）

**行动项**: 为所有关键配置建立多层验证机制。

### 2. AI 约束需要明确规则

AI 的行为约束不能依赖隐式理解，必须在技能文档中明确列出禁止的操作。

**行动项**: 审查所有 AI 技能文档，添加明确的操作约束规则。

### 3. 模型类型需要语义验证

技术验证（格式检查）不足以确保配置的语义正确性。需要验证配置值在业务逻辑上是否合理。

**行动项**: 建立配置语义验证框架，检查配置值的业务逻辑正确性。

### 4. 死代码影响系统可维护性

未使用的代码不仅占用空间，还可能误导开发者，增加系统复杂性。

**行动项**: 定期进行代码清理，使用静态分析工具识别死代码。

## 预防措施

### 短期

- [ ] 为所有关键配置添加业务逻辑验证
- [ ] 审查现有 AI 技能文档，补充操作约束
- [ ] 添加配置更改的集成测试用例
- [ ] 实现配置更改的审计日志

### 长期

- [ ] 建立配置模式（Schema）系统，定义每个配置项的约束
- [ ] 实现配置更改的回滚机制
- [ ] 添加配置兼容性检查工具
- [ ] 建立 AI 行为约束的自动化测试

## 相关文档

- `electron/server.ts` - 服务器 API 验证逻辑
- `bin/alma` - CLI 工具验证机制
- `electron/tools/updateSettings.ts` - 设置更新工具验证
- `electron/skills/bundled/self-management/SKILL.md` - AI 自管理约束规则
- `electron/channels/message-bridge.ts` - 清理的死代码文件