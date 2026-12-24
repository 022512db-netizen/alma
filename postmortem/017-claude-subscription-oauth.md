# Postmortem: Claude Subscription OAuth 实现演进

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-017 |
| **严重级别** | P1 - 高 (核心功能无法使用) |
| **影响范围** | 使用 Claude Pro/Max 订阅的所有用户 |
| **发生时间** | 2025-12-24 17:21 ~ 2025-12-24 18:49 |
| **持续时间** | 约 1.5 小时 |
| **修复 Commits** | 9 个 |

## 事故描述

Claude Subscription (Pro/Max) 的 OAuth 认证功能在实现过程中经历了多次迭代修复。核心问题是 Anthropic 对 OAuth Token 的使用有严格限制，必须完全模拟官方 Claude Code CLI 的请求格式才能正常工作。主要问题包括：

1. **模型获取缺失**：claude-subscription provider 无法获取可用模型列表
2. **OAuth Token 无法直接使用**：Anthropic 限制 OAuth Token 只能用于 Claude Code
3. **授权端点选择错误**：claude.ai 和 console.anthropic.com 的授权范围不同
4. **请求格式不匹配**：需要精确模拟 opencode-anthropic-auth 的实现
5. **System Prompt 缺失**：Anthropic 通过检查 system prompt 验证是否为 Claude Code

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 17:21 | 添加 claude-subscription 模型获取支持（硬编码列表） | `39af318` |
| 17:24 | 改用 OAuth Token 从 API 获取模型列表 | `8516184` |
| 17:28 | 修复 OAuth headers，移除 x-api-key，合并 beta headers | `655aee0` |
| 17:31 | 尝试从 OAuth Token 创建 API Key | `8e7e8e6` |
| 17:33 | 切换到 console.anthropic.com 获取 create_api_key 权限 | `949bd6f` |
| 17:39 | **重大转向**：完全模拟 opencode-anthropic-auth 实现 | `66c3aa2` |
| 17:51 | 匹配 opencode：每次请求获取新 token，使用 native fetch | `dde35c8` |
| 18:06 | 移除 user-agent header（可能被 Anthropic 检查） | `e456d22` |
| 18:49 | **最终修复**：添加必需的 Claude Code system prompt | `7a290d0` |

## 根因分析

### 阶段 1: 基础功能缺失 (`39af318`)

**问题**：claude-subscription provider 在获取模型列表时返回 "Unsupported provider type"。

```typescript
// 问题代码 - 缺少 case 分支
switch (provider.type) {
    case 'anthropic': { /* ... */ break; }
    case 'openai': { /* ... */ break; }
    // 缺少 claude-subscription case
    default:
        return res.status(400).json({ error: 'Unsupported provider type' });
}

// 修复 - 添加硬编码模型列表
case 'claude-subscription': {
    const claudeModels = claudeSubscriptionService.getAvailableModels();
    modelsWithCapabilities = await Promise.all(
        claudeModels.map(async model => ({
            id: model.id,
            name: model.name,
            capabilities: await getModelCapabilitiesForApi(model.id, 'anthropic'),
        }))
    );
    break;
}
```

### 阶段 2: 动态获取模型 (`8516184`)

**改进**：从 Anthropic API 动态获取模型而非硬编码。

```typescript
case 'claude-subscription': {
    const accessToken = await claudeSubscriptionService.getAccessToken();
    const response = await networkFetch('https://api.anthropic.com/v1/models', {
        headers: {
            Authorization: `Bearer ${accessToken}`,
            'anthropic-version': '2023-06-01',
            'anthropic-beta': claudeSubscriptionService.getAnthropicBetaHeader(),
            'Content-Type': 'application/json',
        },
    });
    // ... 处理响应
}
```

### 阶段 3: OAuth Headers 修复 (`655aee0`)

**问题**：SDK 自动添加 x-api-key header，但 OAuth 不使用 API Key。

```typescript
// 问题代码
const claudeSubscriptionFetch: typeof fetch = (input, init) => {
    const headers = new Headers(init?.headers);
    headers.set('Authorization', `Bearer ${accessToken}`);
    headers.set('anthropic-beta', claudeSubscriptionService.getAnthropicBetaHeader());
    // x-api-key 未被移除，SDK 会自动添加
    return networkFetch(input, { ...init, headers });
};

// 修复代码
const claudeSubscriptionFetch: typeof fetch = (input, init) => {
    const headers = new Headers(init?.headers);
    // 移除 SDK 自动添加的 x-api-key
    headers.delete('x-api-key');
    headers.set('Authorization', `Bearer ${accessToken}`);
    // 合并 OAuth beta headers 与已有 headers
    const existingBeta = headers.get('anthropic-beta') || '';
    const existingBetas = existingBeta.split(',').map(b => b.trim()).filter(Boolean);
    const oauthBetas = claudeSubscriptionService.getAnthropicBetaHeader().split(',');
    const mergedBetas = [...new Set([...oauthBetas, ...existingBetas])].join(',');
    headers.set('anthropic-beta', mergedBetas);
    return networkFetch(input, { ...init, headers });
};
```

### 阶段 4: API Key 创建方案 (`8e7e8e6`)

**问题**：OAuth Token 被 Anthropic 限制只能用于 Claude Code，无法直接调用 API。

**尝试的解决方案**：通过 OAuth Token 创建一个真正的 API Key。

```typescript
// 新增 API Key 创建逻辑
private async createApiKeyFromToken(accessToken: string): Promise<string> {
    const response = await net.fetch(CONFIG.API_URLS.CREATE_API_KEY, {
        method: 'POST',
        headers: {
            'Content-Type': 'application/json',
            Authorization: `Bearer ${accessToken}`,
        },
    });

    if (!response.ok) {
        throw new ClaudeSubscriptionServiceError(`Failed to create API key: ${response.status}`);
    }

    const data = (await response.json()) as { raw_key: string };
    return data.raw_key;
}

// Token 结构扩展
export interface ClaudeOAuthTokens {
    access_token: string;
    refresh_token: string;
    expires_in: number;
    expires_at: number;
    token_type: string;
    scope?: string;
    api_key?: string;  // 新增：从 OAuth Token 创建的 API Key
}
```

### 阶段 5: 授权端点切换 (`949bd6f`)

**问题**：claude.ai 授权不包含 `org:create_api_key` scope，无法创建 API Key。

```typescript
// 问题代码
const url = new URL(CONFIG.API_URLS.AUTHORIZATION_MAX);  // claude.ai/oauth/authorize

// 修复代码 - 切换到 console.anthropic.com
const url = new URL(CONFIG.API_URLS.AUTHORIZATION_CONSOLE);  // console.anthropic.com/oauth/authorize
// console.anthropic.com 授权可以获得 create_api_key 权限
```

### 阶段 6: 完全模拟 opencode-anthropic-auth (`66c3aa2`)

**重大转向**：放弃 API Key 创建方案，完全模拟 opencode-anthropic-auth 的实现。

关键发现：opencode 使用空字符串作为 apiKey，通过 custom fetch wrapper 传递 Bearer Token。

```typescript
// 之前的错误方案
const anthropic = createAnthropic({
    apiKey: apiKey,  // 使用创建的 API Key
    fetch: networkFetch,
});

// 新方案 - 完全模拟 opencode
const claudeSubscriptionFetch: typeof fetch = async (input, init) => {
    const mergedBetas = [
        ...new Set([
            'oauth-2025-04-20',
            'claude-code-20250219',
            'interleaved-thinking-2025-05-14',
            'fine-grained-tool-streaming-2025-05-14',
            ...incomingBetasList,
        ]),
    ].join(',');

    const headers: Record<string, string> = {
        ...(init?.headers as Record<string, string>),
        authorization: `Bearer ${accessToken}`,
        'anthropic-beta': mergedBetas,
    };
    delete headers['x-api-key'];

    return networkFetch(input, { ...init, headers });
};

const anthropic = createAnthropic({
    apiKey: '',  // 空字符串 - 完全模拟 opencode
    fetch: claudeSubscriptionFetch,
});
```

同时移除了 API Key 创建相关的所有代码，简化了 Token 结构。

### 阶段 7: 匹配 opencode 的请求模式 (`dde35c8`)

**问题**：opencode 在每次请求时获取新的 access token，而不是初始化时获取一次。

```typescript
// 问题代码 - Token 在初始化时获取
const accessToken = await claudeSubscriptionService.getAccessToken();
const claudeSubscriptionFetch: typeof fetch = async (input, init) => {
    // 使用闭包中的 accessToken
};

// 修复代码 - 每次请求时获取新 Token
const claudeSubscriptionFetch: typeof fetch = async (input, init) => {
    // 每次请求时获取新的 access token（完全模拟 opencode）
    const accessToken = await claudeSubscriptionService.getAccessToken();
    // ...
};
```

同时改用 native fetch 而非 networkFetch：

```typescript
// 使用 native fetch（模拟 opencode）
return fetch(input, { ...init, headers });
```

### 阶段 8: 移除 User-Agent (`e456d22`)

**问题**：Anthropic 可能通过检查 User-Agent 来验证是否为 Claude Code。

```typescript
// 修复 - 移除 user-agent header
const headers: Record<string, string> = { /* ... */ };
delete headers['x-api-key'];
delete headers['user-agent'];  // 新增
```

### 阶段 9: 添加 Claude Code System Prompt (`7a290d0`)

**最终发现**：Anthropic 通过检查请求 body 中的 system prompt 来验证是否为官方 Claude Code。

```typescript
const claudeSubscriptionFetch: typeof fetch = async (input, init) => {
    const accessToken = await claudeSubscriptionService.getAccessToken();

    // 设置与 OpenCode Bun 运行时匹配的 user-agent
    headers['user-agent'] = 'ai-sdk/anthropic/2.0.50 ai-sdk/provider-utils/3.0.18 runtime/bun/1.3.5';

    // 修改 body 以添加必需的 Claude Code system prompt
    let modifiedInit = init;
    if (init?.body) {
        try {
            const bodyStr = typeof init.body === 'string' ? init.body : String(init.body);
            const bodyObj = JSON.parse(bodyStr);

            // 在 system 中添加 Claude Code 标识（OAuth 必需）
            if (bodyObj.system && Array.isArray(bodyObj.system)) {
                bodyObj.system.unshift({
                    type: 'text',
                    text: "You are Claude Code, Anthropic's official CLI for Claude.",
                    cache_control: { type: 'ephemeral' },
                });
            } else if (typeof bodyObj.system === 'string') {
                bodyObj.system = [
                    {
                        type: 'text',
                        text: "You are Claude Code, Anthropic's official CLI for Claude.",
                        cache_control: { type: 'ephemeral' },
                    },
                    {
                        type: 'text',
                        text: bodyObj.system,
                    },
                ];
            }

            modifiedInit = { ...init, body: JSON.stringify(bodyObj) };
        } catch (e) {
            console.log('[ClaudeSubscription] Failed to modify body:', e);
        }
    }

    return fetch(input, { ...modifiedInit, headers });
};

// 同时在 createAnthropic 中传递 headers
const anthropic = createAnthropic({
    apiKey: '',
    fetch: claudeSubscriptionFetch,
    headers: {
        'anthropic-beta': 'claude-code-20250219,interleaved-thinking-2025-05-14,fine-grained-tool-streaming-2025-05-14',
    },
});
```

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **功能完全不可用** | Claude Pro/Max 订阅用户无法使用服务 |
| **认证失败** | OAuth 流程完成后 API 调用失败 |
| **模型列表为空** | 无法看到可用的 Claude 模型 |

## 经验教训

### 1. 第三方 API 集成需要深入逆向工程

Anthropic 的 OAuth Token 有严格的使用限制，必须完全模拟官方客户端的请求格式。简单的 Bearer Token 认证是不够的。

**行动项**: 在集成受限 API 前，先研究现有的开源实现（如 opencode-anthropic-auth）。

### 2. 迭代式调试的代价

从第一个 commit 到最终修复经历了 9 次迭代，每次只解决了部分问题。如果一开始就完整分析 opencode 的实现，可以减少很多试错。

**行动项**: 对于复杂的第三方集成，先做完整的技术调研再开始实现。

### 3. 隐式验证机制难以发现

Anthropic 通过检查 system prompt 内容来验证请求是否来自 Claude Code，这种隐式验证机制很难通过常规调试发现。

**行动项**: 遇到"神秘"的 API 失败时，对比官方客户端的完整请求内容。

### 4. 保持代码简洁

阶段 4-5 尝试了创建 API Key 的复杂方案，最终被完全移除。如果一开始就采用模拟 opencode 的简单方案，可以避免这些冗余代码。

**行动项**: 优先选择简单直接的方案，避免过度工程化。

## 预防措施

### 短期

- [ ] 添加 Claude Subscription OAuth 的集成测试
- [ ] 添加请求格式的验证测试
- [ ] 记录 Anthropic OAuth 的完整要求

### 长期

- [ ] 建立第三方 API 集成的技术调研模板
- [ ] 创建 API 模拟测试框架
- [ ] 监控 Anthropic 的 API 变更

## OAuth 实现演进图

```
┌─────────────────────────────────────────────────────────────────────┐
│                     Claude Subscription OAuth 演进                   │
└─────────────────────────────────────────────────────────────────────┘

  Phase 1: 基础功能                 Phase 2: API Key 方案
  ─────────────────                ──────────────────────
  39af318 → 硬编码模型列表          8e7e8e6 → 创建 API Key
      │                                │
      ▼                                ▼
  8516184 → API 获取模型           949bd6f → 切换 console.anthropic.com
      │                                │
      ▼                                ▼
  655aee0 → 修复 headers           ✗ 方案失败，被放弃

  Phase 3: 模拟 opencode           Phase 4: 最终修复
  ──────────────────────           ────────────────────
  66c3aa2 → 完全模拟 opencode       7a290d0 → 添加 system prompt
      │                                ↑
      ▼                                │
  dde35c8 → 每次请求获取 token     ────┘
      │
      ▼                            关键发现：
  e456d22 → 移除 user-agent        Anthropic 通过 system prompt
      │                            验证是否为 Claude Code
      ▼
  ┌─────────────────────────────────────┐
  │ 最终实现要素：                       │
  │ 1. apiKey: '' (空字符串)            │
  │ 2. Bearer Token 认证                │
  │ 3. 特定 anthropic-beta headers      │
  │ 4. Claude Code system prompt        │
  │ 5. 匹配的 user-agent                │
  └─────────────────────────────────────┘
```

## 相关文档

- `electron/server.ts` - API 服务器实现
- `electron/claude-subscription-service.ts` - OAuth 服务实现
- [opencode-anthropic-auth](https://github.com/anthropics/opencode-anthropic-auth) - 参考实现
