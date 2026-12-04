# Postmortem: ACP/Codex 集成问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-018 |
| **严重级别** | P1 - 高 |
| **影响范围** | 使用 ACP (Agent Communication Protocol) / Claude Code / Codex CLI 集成的用户 |
| **发生时间** | 2025-12-19 ~ 2025-12-20 |
| **持续时间** | 约 2 天 |
| **修复 Commits** | 18 个 |

## 事故描述

ACP (Agent Communication Protocol) 集成是一个新功能，允许 Alma 与外部 AI Agent CLI（如 Claude Code ACP、Codex CLI、Gemini CLI）进行通信。在初始实现和后续迭代中，暴露了多个问题：

1. **命令和包名错误**：Codex ACP 的命令名和 npm 包名配置错误
2. **数据库迁移遗漏**：新增的 `acp_auth_method_id` 列没有迁移脚本
3. **模型 ID 处理问题**：不同 ACP Agent 返回的模型格式不一致
4. **工具管理冲突**：AI SDK 的自动工具选择与 ACP Agent 内部工具管理冲突
5. **认证配置冲突**：同时设置 `ANTHROPIC_AUTH_TOKEN` 和 `ANTHROPIC_API_KEY` 导致认证失败
6. **流处理器 bug**：AI SDK 的 `readUIMessageStream` 合并所有文本，忽略工具调用边界
7. **Agent 循环冲突**：AI SDK 的 agentic loop 与 ACP Agent 的内部循环冲突
8. **会话管理问题**：工作目录变化时未重建会话，命令发现机制不完善
9. **Responses API 代理问题**：Codex 使用 Responses API 时模型映射和 schema 验证失败
10. **第三方 Provider 支持问题**：AiHubMix 等第三方 Provider 的 Base URL 和模型获取逻辑错误

## 时间线

| 日期 | 时间 | 问题 | Commit |
|------|------|------|--------|
| 12-19 | 01:14 | 模型发现超时、ID 规范化、错误提示改进 | `cb9bb57` |
| 12-19 | 01:17 | Codex 包名错误 (@openai -> @zed-industries) | `c45e145` |
| 12-19 | 01:19 | Codex 命令名错误 (codex -> codex-acp) | `1f0449d` |
| 12-19 | 01:27 | 数据库迁移遗漏 | `a0d41e9` |
| 12-19 | 11:39 | Codex 返回 modelId 而非 id | `9c3b865` |
| 12-19 | 11:45 | ACP Provider 不应使用自动工具选择 | `9205e75` |
| 12-19 | 12:07 | "default" 模型 ID 不应传递给 languageModel() | `218e869` |
| 12-19 | 14:01 | SWR 缓存导致命令不刷新 | `685a4b0` |
| 12-19 | 14:24 | cwd 变化时未重建会话 | `24d373d` |
| 12-19 | 15:07 | 命令发现机制改进 | `fe29e8d` |
| 12-19 | 16:50 | AI SDK agentic loop 与 ACP 冲突 | `c4706f5` |
| 12-19 | 17:30 | 自定义流处理器修复文本/工具顺序 | `309e9e1` |
| 12-19 | 17:38 | 使用 'input-streaming' 替代 'pending' 状态 | `f5eb33a` |
| 12-20 | 17:36 | Claude Code ACP 不应使用 authMethodId | `b4c2f23` |
| 12-20 | 17:47 | 移除 ANTHROPIC_API_KEY 避免认证冲突 | `0bc0d71` |
| 12-20 | 19:03 | Responses API 使用用户选择的模型 | `f13acbc` |
| 12-20 | 19:09 | Responses API schema 验证增强 | `2f74730` |
| 12-20 | 19:37 | AiHubMix 支持修复 | `172a2f0` |

## 根因分析

### 问题 1: 命令和包名配置错误 (`c45e145`, `1f0449d`)

**问题**：Codex ACP 的 npm 包和命令名在初始实现时配置错误。

**修复**：

```typescript
// 修复前
const installInstructions = {
    codex: 'npm install -g @openai/codex',
};
acpCommand: 'codex',
acpArgs: ['--acp'] as string[],

// 修复后
const installInstructions = {
    'codex-acp': 'npm install -g @zed-industries/codex-acp',
};
acpCommand: 'codex-acp',
acpArgs: [] as string[],
```

### 问题 2: 数据库迁移遗漏 (`a0d41e9`)

**问题**：新增 `acp_auth_method_id` 列时没有添加迁移脚本，导致现有数据库缺少该列。

**修复**（3 行）：

```typescript
// electron/database-sqlite.ts
try {
    this.sqlite.exec('ALTER TABLE providers ADD COLUMN acp_auth_method_id TEXT');
} catch {}
```

### 问题 3: 模型 ID 格式不一致 (`cb9bb57`, `9c3b865`, `218e869`)

**问题**：不同 ACP Agent 返回的模型格式不一致：
- Claude Code 返回 `"Default (recommended)"`（显示名称）
- Codex 返回 `{ modelId: "gpt-5-codex-low", name: "..." }`（使用 `modelId` 而非 `id`）
- 某些 Agent 传递 `"default"` 会触发未实现的 `session/set_model` 方法

**修复**：

```typescript
// 1. 规范化显示名称为实际 ID
const normalizeModelId = (displayName: string): string => {
    return displayName.split(/[\s(]/)[0].toLowerCase();
};

// 2. 处理 Codex 的 modelId 字段
if (m.modelId) {
    modelId = m.modelId;
    modelName = m.name || m.modelId;
}

// 3. "default" 不传递给 languageModel()
if (normalizedModelId === 'default') {
    model = acpProvider.languageModel();  // 无参数
} else {
    model = acpProvider.languageModel(normalizedModelId);
}
```

### 问题 4: 工具管理冲突 (`9205e75`)

**问题**：AI SDK 的自动工具选择、Artifact 工具注入、Skills 工具注入与 ACP Agent 的内部 MCP 工具管理冲突。

**修复**：

```typescript
// 跳过 ACP Provider 的自动工具选择
if (provider.type !== 'acp' && opts?.toolKeys?.length === 1 && opts.toolKeys[0] === AUTO_TOOL_SELECTION) {
    // 自动工具选择逻辑...
}

// ACP Provider 不注入工具
if (provider.type !== 'acp') {
    // Artifact 工具注入
    // Skills 工具注入
}

// ACP Provider 使用 provider.tools
const selectedTools = provider.type === 'acp' ? acpSession?.provider.tools : this.resolveToolSelection(...);
```

### 问题 5: 认证配置冲突 (`b4c2f23`, `0bc0d71`)

**问题**：
1. 同时设置 `ANTHROPIC_AUTH_TOKEN` 和 `ANTHROPIC_API_KEY`（即使为空）会导致 Claude Code 认证冲突
2. Claude Code ACP 使用环境变量认证，不应调用未实现的 `authenticate` 方法

参考: https://github.com/anthropics/claude-code/issues/9515

**修复**：

```typescript
// 移除 ANTHROPIC_API_KEY
// 修复前
apiProviderEnv = {
    ANTHROPIC_AUTH_TOKEN: linkedProvider.apiKey,
    ANTHROPIC_API_KEY: '',  // 导致冲突
};

// 修复后
apiProviderEnv = {
    ANTHROPIC_AUTH_TOKEN: linkedProvider.apiKey,
    // 注意: 不要设置 ANTHROPIC_API_KEY - 会与 ANTHROPIC_AUTH_TOKEN 冲突
};

// 跳过 Claude Code ACP 的 authMethodId
const authMethodId = provider.acpCommand === 'claude-code-acp' ? undefined : provider.acpAuthMethodId;
```

### 问题 6: 流处理器文本/工具顺序错误 (`309e9e1`, `f5eb33a`)

**问题**：AI SDK 的 `readUIMessageStream` 有 bug，会将所有文本合并到一个 part 中，忽略工具调用边界。这导致工具调用后的文本被错误地合并到工具调用前，使工具看起来出现在消息末尾。

**修复**：实现自定义流处理器 `processACPFullStream`（395 行代码）：

```typescript
async function* processACPFullStream(
    fullStream: AsyncIterable<TextStreamPart<ToolSet>>,
    options?: { onError?: (error: unknown) => void }
): AsyncGenerator<UIMessage> {
    const parts: UIPart[] = [];
    let currentTextId: string | null = null;
    let currentTextContent = '';

    const flushCurrentText = () => {
        if (currentTextId && currentTextContent) {
            parts.push({ type: 'text', text: currentTextContent, state: 'done' });
            currentTextId = null;
            currentTextContent = '';
        }
    };

    for await (const part of fullStream) {
        switch (part.type) {
            case 'tool-input-start':
                // 关键: 在工具前刷新当前文本
                flushCurrentText();
                // ...添加工具 part
                break;
            case 'text-delta':
                // 处理 ACP Provider 不一致的 text-delta id
                if (currentTextId !== part.id) {
                    flushCurrentText();
                    currentTextId = part.id;
                }
                currentTextContent += part.text;
                break;
            // ...其他 case
        }
    }
}
```

### 问题 7: Agent 循环冲突 (`c4706f5`)

**问题**：AI SDK 在收到工具调用事件后会自动继续（agentic loop），但 ACP Agent 内部已经处理了工具调用。这导致使用 ACP Provider + Artifacts 时出现重复的 Agent 循环。

**修复**：

```typescript
// ACP Provider 设置 maxSteps=1 禁用自动继续
const isAcpProvider = provider.type === 'acp';

const result = streamText({
    model: aiModel,
    // ACP: maxSteps=1 禁用自动继续 (ACP 内部处理工具)
    // 其他: 使用 stepCountIs 限制自主工具步骤
    ...(isAcpProvider ? { maxSteps: 1 } : { stopWhen: stepCountIs(MAX_AUTONOMOUS_TOOL_STEPS) }),
});
```

### 问题 8: 会话管理问题 (`24d373d`, `fe29e8d`, `685a4b0`)

**问题**：
1. 工作目录变化时复用旧会话，导致命令和上下文不正确
2. 命令发现等待整个流完成，而不是收到 `available_commands_update` 后立即返回
3. SWR 缓存导致切换线程/Provider 时命令不刷新

**修复**：

```typescript
// 1. cwd 变化时重建会话
if (existingSession.config.cwd !== config.cwd) {
    console.log(`[ACP] CWD changed, recreating session`);
    existingSession.provider.cleanup();
    this.sessions.delete(sessionKey);
}

// 2. 命令发现不阻塞流完成
void (async () => {
    for await (const _ of textStream) {
        // 消费流但不等待
    }
})();
// 等待 available_commands_update 事件

// 3. SWR 配置强制刷新
{
    revalidateOnMount: true,
    revalidateIfStale: true,
    keepPreviousData: false,
}
```

### 问题 9: Responses API 代理问题 (`f13acbc`, `2f74730`)

**问题**：
1. Codex 使用 Responses API 时，自动选择第一个启用的模型，而非用户选择的模型
2. Schema 验证不支持 `include` 字段和未知输入类型（如 `item_reference`）

**修复**：

```typescript
// 1. 存储用户选择的模型
interface ACPSessionConfig {
    linkedProviderId?: string;
    targetModelId?: string;
}

// 查询时优先使用用户选择的模型
const userSelectedModel = acpSessionManager.getTargetModelForLinkedProvider(providerId);
if (userSelectedModel) {
    targetModel = userSelectedModel;
}

// 2. 增强 schema 验证
export const createResponseParamsSchema = z.object({
    include: z.array(z.string()).optional(),  // 新增
    input: z.union([
        // ...现有类型
        // 新增: 捕获未知类型
        z.object({ type: z.string() }).passthrough(),
    ]),
});
```

### 问题 10: AiHubMix 支持问题 (`172a2f0`)

**问题**：
1. AiHubMix 的 ANTHROPIC_BASE_URL 设置为 `https://aihubmix.com/anthropic`，但正确应该是 `https://aihubmix.com`
2. 模型列表获取使用了 Anthropic API 格式，但 AiHubMix 使用 OpenAI 兼容 API

**修复**：

```typescript
// 1. 修正 Base URL
case 'aihubmix':
    baseURL = 'https://aihubmix.com';  // 而非 /anthropic
    break;

// 2. 使用 OpenAI 兼容 API 获取模型列表
case 'aihubmix':
    modelsApiURL = (linkedProvider.baseURL || 'https://aihubmix.com/v1') + '/models';
    headers = { Authorization: `Bearer ${linkedProvider.apiKey}` };
    break;
```

同时添加 UI 提示，提醒用户 Claude Code 使用 Anthropic API，需要使用 Claude 模型名称。

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **ACP Provider 无法启动** | 高 | 命令名/包名错误，CLI 找不到 |
| **数据库错误** | 高 | 缺少列导致 Provider 创建失败 |
| **模型选择失败** | 中 | 模型 ID 格式不匹配 |
| **工具执行混乱** | 高 | AI SDK 与 ACP 工具管理冲突 |
| **认证失败** | 高 | Claude Code 无法使用第三方 API |
| **消息显示错乱** | 中 | 工具调用位置错误 |
| **重复响应** | 高 | Agent 循环冲突导致重复执行 |
| **命令不可用** | 中 | 切换后命令未刷新 |
| **错误的模型被调用** | 中 | Responses API 模型映射错误 |
| **第三方 Provider 不工作** | 中 | AiHubMix 等配置错误 |

## 经验教训

### 1. 第三方依赖需要验证实际命名

**问题**：假设命令名为 `codex`，实际为 `codex-acp`；假设包名为 `@openai/codex`，实际为 `@zed-industries/codex-acp`。

**行动项**: 集成第三方工具前，验证实际的包名、命令名、API 格式。

### 2. 数据库 schema 变更必须有迁移

**问题**：新增列没有添加迁移脚本。

**行动项**: 建立 schema 变更必须伴随迁移脚本的规范。

### 3. AI SDK 行为可能与自定义 Agent 冲突

**问题**：AI SDK 的 agentic loop、工具管理、流处理与 ACP Agent 内部机制冲突。

**行动项**:
- 使用 ACP 等外部 Agent 时，禁用 AI SDK 的自动行为
- 必要时实现自定义流处理器
- 明确标识哪些 Provider 是 "透传" 类型

### 4. 认证机制需要理解底层行为

**问题**：同时设置多个认证环境变量导致冲突，调用未实现的方法导致错误。

**行动项**: 阅读第三方工具的认证文档，理解环境变量的优先级和互斥关系。

### 5. API 格式不统一需要适配层

**问题**：不同 ACP Agent 返回的模型格式、输入格式不一致。

**行动项**: 建立标准化的适配层，处理不同 Agent 的格式差异。

### 6. 缓存策略需要考虑状态变化

**问题**：SWR 缓存导致切换 Provider/Thread 后数据不刷新。

**行动项**: 明确哪些数据是状态相关的，需要在状态变化时强制刷新。

## 预防措施

### 短期

- [ ] 添加 ACP 集成的端到端测试（Claude Code、Codex、Gemini）
- [ ] 添加认证配置的单元测试
- [ ] 添加流处理的集成测试
- [ ] 验证所有第三方包名和命令名

### 长期

- [ ] 建立 ACP Provider 抽象层，统一处理不同 Agent 的差异
- [ ] 实现 ACP 协议的完整测试套件
- [ ] 建立第三方集成的验证清单
- [ ] 考虑使用 schema 验证而非假设 API 格式

## 架构改进建议

### ACP Provider 适配层

```typescript
interface ACPProviderAdapter {
    // 标准化模型格式
    normalizeModels(raw: unknown[]): Model[];

    // 认证配置
    getAuthEnv(config: ProviderConfig): Record<string, string>;

    // 是否需要禁用 AI SDK 自动行为
    disableAgenticLoop: boolean;

    // 流处理器
    processStream?: typeof processACPFullStream;
}

const adapters: Record<string, ACPProviderAdapter> = {
    'claude-code-acp': { /* Claude Code 特定逻辑 */ },
    'codex-acp': { /* Codex 特定逻辑 */ },
    'gemini': { /* Gemini 特定逻辑 */ },
};
```

## 相关文档

- `electron/server.ts` - ACP Provider 集成主逻辑
- `electron/acp-session-manager.ts` - ACP 会话管理
- `electron/responses-api.ts` - Responses API 代理
- `electron/database-sqlite.ts` - 数据库迁移
- `src/components/settings/NewProvidersSettings.tsx` - Provider 配置 UI
- `src/hooks/useACPCommands.ts` - 命令获取 Hook
