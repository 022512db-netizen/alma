# Postmortem: 网络代理配置问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-036 |
| **严重级别** | P2 - 中等 (功能受限问题) |
| **影响范围** | 所有使用网络代理的用户，包括插件提供商、网络搜索和网页抓取功能 |
| **发生时间** | 2026-01-13 |
| **持续时间** | 约 13 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

在网络代理配置的环境下，应用的多个核心网络功能无法正常工作。具体表现为：

1. **插件提供商连接失败**：第三方AI模型提供商（如 Google、Anthropic、OpenAI 等）通过插件系统调用时无法通过代理连接
2. **插件管理器网络请求失败**：从 GitHub 下载插件、获取插件市场信息等操作无法通过代理执行
3. **网络搜索工具失效**：WebSearch 工具的 BrowserWindow 无法通过代理访问搜索引擎
4. **网页抓取工具失效**：WebFetch 工具的 BrowserWindow 无法通过代理访问目标网页
5. **代理认证失败**：配置了用户名密码的代理服务器无法正确进行身份验证

这些问题导致用户在代理环境下无法使用大部分需要网络连接的功能，严重影响了应用的可用性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-01-13 23:29 | 修复 postmortem 生成脚本质量 | `dd3ffd2` |
| 2026-01-13 23:42 | **主要修复**：应用代理设置到插件和网络工具 | `ef7a625` |

## 根因分析

### 问题 1: 插件提供商SDK未使用代理配置

**文件**: `electron/ai-model.ts`

**问题**：插件提供商的SDK配置中，自定义的 fetch 函数没有被正确包装以支持代理设置。系统虽然有 `networkFetch` 作为默认的代理aware的fetch实现，但当插件提供自定义fetch时，这个自定义fetch不会应用代理设置。

```typescript
// 问题代码
const google = createGoogleGenerativeAI({
    apiKey: sdkConfig.apiKey,
    baseURL: sdkConfig.baseURL,
    fetch: sdkConfig.fetch ?? networkFetch,  // 自定义fetch没有代理支持
    headers: sdkConfig.headers,
});
```

**修复**：引入 `wrapFetchWithProxy()` 函数，确保所有自定义fetch都能正确应用代理设置。

```typescript
// 修复代码
const google = createGoogleGenerativeAI({
    apiKey: sdkConfig.apiKey,
    baseURL: sdkConfig.baseURL,
    fetch: wrapFetchWithProxy(sdkConfig.fetch),  // 包装自定义fetch以支持代理
    headers: sdkConfig.headers,
});
```

### 问题 2: 插件管理器直接使用原生fetch

**文件**: `electron/plugins/pluginManager.ts`

**问题**：插件管理器在下载插件、获取插件清单等网络操作中直接使用了浏览器原生的 `fetch` 函数，完全绕过了应用的网络配置层。

```typescript
// 问题代码
const zipResponse = await fetch(zipUrl);  // 直接使用原生fetch
const response = await fetch(manifestUrl);  // 直接使用原生fetch
const response = await fetch(this.MARKETPLACE_REGISTRY_URL, { cache: 'no-store' });  // 直接使用原生fetch
```

**修复**：将所有 `fetch` 调用替换为 `networkFetch`，确保网络请求通过代理执行。

```typescript
// 修复代码
const zipResponse = await networkFetch(zipUrl);  // 使用代理aware的fetch
const response = await networkFetch(manifestUrl);  // 使用代理aware的fetch
const response = await networkFetch(this.MARKETPLACE_REGISTRY_URL, { cache: 'no-store' });  // 使用代理aware的fetch
```

### 问题 3: BrowserWindow缺少代理认证支持

**文件**: `electron/tools/webSearch.ts`, `electron/tools/webFetch.ts`

**问题**：虽然通过 `applyProxyToSession()` 设置了代理，但没有处理代理服务器的身份验证。当代理服务器需要用户名和密码时，BrowserWindow 无法自动提供认证信息。

```typescript
// 问题代码 - 只应用了代理设置，没有认证支持
await applyProxyToSession(webSearchSession);
```

**修复**：添加 `setupProxyAuth()` 调用，监听 login 事件并自动提供代理认证信息。

```typescript
// 修复代码
await applyProxyToSession(webSearchSession);
// 新增：设置代理认证
setupProxyAuth(searchWindow.webContents);
```

### 问题 4: 缺少通用的代理包装机制

**文件**: `electron/network.ts`

**问题**：系统缺少一个通用的机制来为自定义fetch函数添加代理支持。每个模块都需要手动处理代理设置，导致遗漏和不一致。

```typescript
// 修复代码 - 新增通用代理包装函数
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
```

### 问题 5: 代理认证机制不完整

**文件**: `electron/network.ts`

**问题**：原有的代理认证实现只在 session 级别设置了请求头拦截，但没有正确处理 webContents 的 login 事件，导致需要交互式认证的代理无法工作。

```typescript
// 修复代码 - 新增专门的代理认证设置函数
export function setupProxyAuth(webContents: Electron.WebContents): void {
    const settings = getNetworkSettings();
    const proxy = settings.proxy;

    if (proxy.enabled && proxy.username) {
        webContents.on('login', (event, _details, authInfo, callback) => {
            if (authInfo.isProxy) {  // 只响应代理认证请求
                event.preventDefault();
                callback(proxy.username!, proxy.password || '');
            }
        });
    }
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `ef7a625` | 应用HTTP代理设置到插件提供商和网络工具 |
| `dd3ffd2` | 改进postmortem生成脚本质量 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **插件功能失效** | 高 | 所有第三方AI模型插件无法连接，用户无法使用非官方模型 |
| **插件管理失效** | 中 | 无法从插件市场下载新插件或更新现有插件 |
| **网络搜索失效** | 中 | WebSearch工具无法访问搜索引擎，影响信息查询功能 |
| **网页抓取失效** | 中 | WebFetch工具无法访问目标网页，影响内容获取功能 |
| **代理认证失败** | 中 | 企业用户的认证代理无法正常工作 |

## 经验教训

### 1. 网络层抽象不充分

系统中存在多个网络访问路径，部分绕过了统一的网络配置层。这导致代理设置无法全面生效。

**行动项**: 建立统一的网络访问抽象层，确保所有网络请求都通过配置的代理和认证机制。

### 2. 第三方SDK集成缺少代理考虑

在集成第三方SDK时，没有充分考虑网络代理的需求。许多企业环境都需要通过代理访问外部服务。

**行动项**: 建立第三方SDK集成的网络配置检查清单，确保所有外部网络访问都支持代理。

### 3. BrowserWindow网络配置容易遗漏

Electron 的 BrowserWindow 需要单独配置代理认证，这个步骤容易在新功能开发中被遗漏。

**行动项**: 封装 BrowserWindow 创建的标准模式，自动应用网络配置。

## 预防措施

### 短期

- [ ] 审查所有直接使用 `fetch` 的代码位置，确保使用 `networkFetch`
- [ ] 为所有现有的 BrowserWindow 实例添加代理认证支持
- [ ] 添加网络代理配置的集成测试

### 长期

- [ ] 重构网络层，建立统一的代理配置中间件
- [ ] 开发 BrowserWindow 创建的标准化工厂方法
- [ ] 建立第三方SDK集成的网络配置标准化流程
- [ ] 添加网络配置验证的开发时检查工具

## 相关文档

- `electron/ai-model.ts` - AI模型提供商SDK配置
- `electron/network.ts` - 网络层和代理配置
- `electron/plugins/pluginManager.ts` - 插件管理器网络请求
- `electron/server.ts` - 服务器端代理配置应用
- `electron/tools/webFetch.ts` - 网页抓取工具代理配置
- `electron/tools/webSearch.ts` - 网络搜索工具代理配置
- `scripts/postmortem-generate.ts` - 事故报告生成脚本改进