# Postmortem: 网络代理配置支持

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-038 |
| **严重级别** | P2 - 中等 (功能缺陷，影响企业用户) |
| **影响范围** | 使用 HTTP 代理的企业用户，使用插件提供商的用户，使用 Web 工具的用户 |
| **发生时间** | 2026-01-13 ~ 2026-01-14 |
| **持续时间** | 约 25 小时 |
| **修复 Commits** | 2 个 |

## 事故描述

系统存在两个相关的网络配置问题：

1. **代理配置未应用到关键组件**：插件提供商、Web 搜索和 Web 抓取工具没有应用用户配置的 HTTP 代理设置，导致在企业网络环境中无法正常工作
2. **插件提供商支持不完整**：系统缺乏统一的提供商抽象层，导致插件提供商在某些关键功能中被忽略，包括模型测试、模型列表获取、以及作为工具模型使用时的支持

这些问题主要影响企业用户和使用插件提供商的用户，导致网络请求失败、"模型提供商未找到"错误，以及工具功能不可用。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-13 23:54 | 修复网络代理配置应用到插件提供商和 Web 工具 | `db2fd07` |
| 01-14 02:15 | 添加统一提供商抽象层支持插件提供商 | `150cb33` |

## 根因分析

### 问题 1: 插件提供商和 Web 工具缺少代理配置

**文件**: `electron/ai-model.ts`, `electron/plugins/pluginManager.ts`, `electron/tools/webFetch.ts`, `electron/tools/webSearch.ts`

**问题**：系统虽然有完善的代理配置机制，但插件提供商的 SDK 调用和 Web 工具没有应用这些设置，导致在企业网络环境中无法访问外部 API。

```typescript
// 问题代码 - 插件提供商直接使用 SDK 默认 fetch
const google = createGoogleGenerativeAI({
    apiKey: sdkConfig.apiKey,
    baseURL: sdkConfig.baseURL,
    fetch: sdkConfig.fetch ?? networkFetch,
    headers: sdkConfig.headers,
});

// 问题代码 - 插件管理器使用原生 fetch
const response = await fetch(this.MARKETPLACE_REGISTRY_URL, { cache: 'no-store' });
```

**修复**：添加 `wrapFetchWithProxy()` 函数统一处理代理配置，并在所有网络调用中应用。

```typescript
// 修复代码 - 包装自定义 fetch 以支持代理
export function wrapFetchWithProxy(customFetch?: typeof fetch): typeof fetch {
    if (!customFetch) {
        return networkFetch;
    }

    return async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
        const settings = getNetworkSettings();
        const dispatcher = getProxyDispatcher(settings);
        
        const headers = new Headers(init?.headers ?? undefined);
        if (settings.userAgent) {
            headers.set('User-Agent', settings.userAgent);
        }

        return customFetch(input, {
            ...init,
            headers,
            dispatcher,
        } as InternalRequestInit);
    };
}

// 修复代码 - 插件提供商应用代理配置
const google = createGoogleGenerativeAI({
    apiKey: sdkConfig.apiKey,
    baseURL: sdkConfig.baseURL,
    fetch: wrapFetchWithProxy(sdkConfig.fetch),
    headers: sdkConfig.headers,
});

// 修复代码 - 插件管理器使用 networkFetch
const response = await networkFetch(this.MARKETPLACE_REGISTRY_URL, { cache: 'no-store' });
```

### 问题 2: 缺少代理身份验证支持

**文件**: `electron/network.ts`, `electron/tools/webFetch.ts`, `electron/tools/webSearch.ts`

**问题**：Electron 的 BrowserWindow 没有正确处理代理身份验证，导致需要认证的代理服务器无法使用。

```typescript
// 问题代码 - 代理认证逻辑与会话耦合
export async function applyProxyToSession(session: Electron.Session): Promise<void> {
    const proxyConfig = buildElectronProxyConfig();
    await session.setProxy(proxyConfig);
    
    // 代理认证处理混在会话配置中
    if (proxy.enabled && proxy.username) {
        session.webRequest.onBeforeSendHeaders(...);
    }
}
```

**修复**：分离代理身份验证逻辑，创建专门的 `setupProxyAuth()` 函数。

```typescript
// 修复代码 - 独立的代理身份验证设置
export function setupProxyAuth(webContents: Electron.WebContents): void {
    const settings = getNetworkSettings();
    const proxy = settings.proxy;

    if (proxy.enabled && proxy.username) {
        webContents.on('login', (event, _details, authInfo, callback) => {
            if (authInfo.isProxy) {
                event.preventDefault();
                callback(proxy.username!, proxy.password || '');
            }
        });
    }
}

// 修复代码 - Web 工具应用代理认证
const fetchWindow = new BrowserWindow({...});
await applyProxyToSession(webFetchSession);
setupProxyAuth(fetchWindow.webContents);
```

### 问题 3: 插件提供商缺乏统一抽象

**文件**: `electron/ai-model.ts`, `electron/database-sqlite.ts`, `electron/server.ts`

**问题**：系统只考虑数据库提供商，插件提供商在多个关键功能中被忽略，导致"提供商未找到"错误。

```typescript
// 问题代码 - 只查询数据库提供商
const provider = databaseService.getProviderById(providerId);
if (!provider || !provider.enabled) {
    return res.status(404).json({ error: 'Provider not found' });
}

// 问题代码 - 函数名没有明确范围
getProviderById(id: string): Provider | undefined {
    return this.db.select().from(providers).where(eq(providers.id, id)).get();
}
```

**修复**：创建 `UnifiedProvider` 接口和 `getUnifiedProvider()` 函数，统一处理两种提供商类型。

```typescript
// 修复代码 - 统一提供商接口
export interface UnifiedProvider {
    id: string;
    type: string;
    enabled: boolean;
    models?: StoredProviderModel[];
    isPlugin: boolean;
    dbProvider?: Provider;
}

export async function getUnifiedProvider(providerId: string): Promise<UnifiedProvider | null> {
    if (isPluginProvider(providerId)) {
        const isAuth = await providerRegistry.isAuthenticated(providerId);
        if (!isAuth) return null;
        
        const sdkType = providerRegistry.getSDKType(providerId);
        return {
            id: providerId,
            type: sdkType ?? 'openai',
            enabled: true,
            isPlugin: true,
        };
    } else {
        const provider = databaseService.getProviderByIdFromDatabaseOnly(providerId);
        if (!provider || !provider.enabled) return null;
        
        return {
            id: provider.id,
            type: provider.type,
            enabled: provider.enabled,
            models: provider.models,
            isPlugin: false,
            dbProvider: provider,
        };
    }
}

// 修复代码 - 明确函数作用域，防止误用
/**
 * ⚠️ WARNING: This does NOT include plugin providers!
 * For most use cases, use `getUnifiedProvider()` from ai-model.ts instead
 */
getProviderByIdFromDatabaseOnly(id: string): Provider | undefined {
    return this.db.select().from(providers).where(eq(providers.id, id)).get();
}
```

### 问题 4: 插件提供商测试和模型获取缺失

**文件**: `electron/server.ts`

**问题**：`testProvider` 和 `getProviderModels` 端点只处理数据库提供商，插件提供商测试失败。

```typescript
// 问题代码 - 只测试数据库提供商
const provider = databaseService.getProviderById(providerId);
if (!provider) {
    return res.status(404).json({ error: 'Provider not found' });
}
```

**修复**：添加插件提供商的专门处理逻辑。

```typescript
// 修复代码 - 支持插件提供商测试
if (providerRegistry.isPluginProvider(providerId)) {
    return this.testPluginProvider(res, providerId, requestedModelId);
}

private async testPluginProvider(res: express.Response, providerId: string, requestedModelId?: string) {
    const isAuth = await providerRegistry.isAuthenticated(providerId);
    if (!isAuth) {
        return res.status(400).json({ error: 'Plugin provider not authenticated' });
    }

    const models = await providerRegistry.getModels(providerId);
    const testModelId = requestedModelId || models[0].id;
    
    const aiModel = await getAIModelByProviderId(providerId, testModelId);
    const result = await generateText({
        model: aiModel,
        messages: [{ role: 'user', content: 'Hi' }],
        maxOutputTokens: 16,
    });
    
    return res.json({
        success: true,
        latencyMs: Date.now() - startTime,
        modelId: testModelId,
    });
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `db2fd07` | 修复网络代理配置应用到插件提供商和 Web 工具 |
| `150cb33` | 添加统一提供商抽象层支持插件提供商 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **网络连接失败** | 高 | 企业用户无法通过代理访问插件提供商和 Web 工具 |
| **功能不可用** | 高 | Web 搜索和 Web 抓取在代理环境中完全失效 |
| **模型测试失败** | 中 | 插件提供商无法进行连接测试，影响配置验证 |
| **模型列表获取失败** | 中 | 无法获取插件提供商的可用模型列表 |
| **工具模型错误** | 中 | 使用插件提供商作为工具模型时出现"提供商未找到"错误 |

## 经验教训

### 1. 网络配置需要全局一致性

系统中的网络配置（代理、用户代理等）需要在所有网络调用点统一应用。当添加新的网络访问组件时，必须确保它们都使用统一的网络配置。

**行动项**: 建立网络配置检查清单，新增网络功能时必须验证代理配置应用。

### 2. 抽象层的重要性

当系统支持多种同类型的数据源（如数据库提供商和插件提供商）时，需要建立统一的抽象层，避免在各个使用点重复实现分支逻辑。

**行动项**: 审查其他可能需要统一抽象的模块，建立设计模式指南。

### 3. 函数命名应明确作用域

当存在相似功能但作用域不同的函数时，命名应该明确表达其限制，避免开发者误用。

**行动项**: 添加代码审查规则，检查函数命名是否明确表达其作用域和限制。

## 预防措施

### 短期

- [ ] 添加网络代理的端到端测试，覆盖插件提供商和 Web 工具
- [ ] 建立网络配置使用检查清单，确保新功能正确应用代理设置
- [ ] 添加插件提供商功能的集成测试

### 长期

- [ ] 设计统一的网络客户端工厂，所有网络调用都通过此工厂创建
- [ ] 实现提供商管理的完全统一抽象，消除数据库/插件提供商的区别
- [ ] 建立企业网络环境的自动化测试环境

## 架构建议

### 推荐的网络配置应用模式

```
网络配置中心
    │
    ├─ networkFetch (基础网络调用)
    │
    ├─ wrapFetchWithProxy (包装自定义 fetch)
    │       │
    │       ├─ 插件提供商 SDK
    │       └─ 第三方库 fetch
    │
    └─ setupProxyAuth (Electron 窗口代理认证)
            │
            ├─ WebFetch BrowserWindow
            └─ WebSearch BrowserWindow
```

### 推荐的提供商抽象模式

```
UnifiedProvider 接口
    │
    ├─ 数据库提供商
    │       │
    │       ├─ 用户配置的提供商
    │       └─ 内置提供商配置
    │
    └─ 插件提供商
            │
            ├─ MCP 提供商
            └─ 插件注册表提供商
```

## 相关文档

- `electron/ai-model.ts` - AI 模型创建和插件提供商支持
- `electron/network.ts` - 网络配置和代理管理
- `electron/plugins/pluginManager.ts` - 插件管理器网络调用
- `electron/server.ts` - API 服务器提供商处理
- `electron/database-sqlite.ts` - 数据库提供商管理
- `electron/tools/webFetch.ts` - Web 抓取工具
- `electron/tools/webSearch.ts` - Web 搜索工具