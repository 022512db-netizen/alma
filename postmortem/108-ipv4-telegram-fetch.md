# Postmortem: IPv4 优先网络请求与 Telegram 连接修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-108 |
| **严重级别** | P1 - 高优先级（核心网络功能异常，影响外部服务连接） |
| **影响范围** | 所有在网络设置中启用“优先使用 IPv4（preferIpv4）”且未配置代理，或依赖包装后的 fetch 访问 AI/Telegram 等外部服务的用户 |
| **发生时间** | 2026-04-12 14:00 ~ 2026-04-12 15:07 |
| **持续时间** | 约 1 小时 7 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故与网络层 IPv4 优先逻辑的实现缺陷有关。系统为解决部分网络环境下 IPv6 地址可解析但不可达、从而导致 Telegram 等服务请求出现 `fetch failed` 的问题，引入了 `preferIpv4` 配置项，期望在启用后强制 DNS 解析优先返回 IPv4 地址。

然而，第一阶段修复虽然识别到了“无代理场景下 IPv4 DNS lookup 未初始化”的问题，并尝试在 `networkFetch` 中补充 `dns.lookup(family: 4)` 逻辑，但实现方式依赖了传递给 `globalThis.fetch` 的 `dns: { lookup }` 参数。该参数并不被原生 `fetch` 实际支持，因此配置虽然存在、代码虽然执行，但 IPv4 优先策略在无代理场景下依然没有生效。结果是：在存在“IPv6 解析成功但链路不可达”的网络环境中，Telegram 请求仍然优先走 IPv6，最终继续报错 `fetch failed`。

此外，这一问题不仅影响主网络请求函数 `networkFetch`，也影响通过 `wrapFetchWithProxy` 包装后提供给 AI Provider SDK 使用的请求路径，导致部分通过 SDK 发起的外部请求同样无法应用 IPv4 优先策略。

从用户视角看，问题表现为：
- 已启用“优先使用 IPv4”，但 Telegram 请求仍然失败；
- 无代理环境下配置项看似可用，实际无效；
- 某些 SDK 请求路径与主请求路径行为不一致，造成排障困难；
- 配置变更没有达到预期效果，给用户造成“设置已生效但问题依旧”的困惑。

这是一次典型的“修复不完整 + 底层 API 能力误判”导致的网络功能失效事故。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-12 14:00 | 首次修复：在无代理场景初始化 IPv4 DNS lookup，尝试修复 Telegram fetch 失败问题 | `d175a2e2` |
| 2026-04-12 15:07 | 二次修复：改用 undici Agent 的 `connect.lookup` 强制 IPv4，移除对不受支持的 `fetch dns` 参数依赖，并同步修复 SDK 包装 fetch 路径 | `7916e6c2` |

## 根因分析

### 核心问题：将 IPv4 优先逻辑错误地绑定在“代理初始化路径”上

系统原有设计中，IPv4 优先相关的 DNS lookup 初始化逻辑被放在 `getProxyDispatcher()` 这一代理分发器构建路径中。该设计隐含了一个错误前提：**只有代理场景才需要构建底层网络连接策略**。实际上，IPv4 优先属于连接层策略，应独立于是否启用代理存在。

当用户未配置代理时，`getProxyDispatcher()` 会直接返回，导致 `preferIpv4` 所依赖的 lookup 从未初始化。结果是配置项虽存在，但在最常见的“无代理直连”场景下完全失效。

### 核心问题：误以为 `globalThis.fetch` 支持 `dns` 选项

第一次修复进一步暴露出第二层根因：实现者尝试通过向 `fetch()` 传递 `dns: { lookup }` 参数来控制 DNS 解析行为。但该能力仅适用于特定的 undici 内部接口或特定实现上下文，不会被当前使用的原生 `fetch` 实际采用。由于该参数被静默忽略，系统没有报错，也没有达到预期效果，形成了“看似已修复，实际未生效”的隐蔽故障。

### 核心问题：网络请求入口存在多条路径，但配置策略未统一下沉

系统中至少存在两条关键请求路径：

1. `networkFetch`：主网络请求封装；
2. `wrapFetchWithProxy`：为自定义/SDK fetch 包装 dispatcher。

第一次修复仅修改了 `networkFetch` 中的参数拼装逻辑，没有统一抽象“根据设置获取 dispatcher”的行为，也没有确保包装后的 SDK 请求与主请求使用相同的 IPv4 优先策略。这使得同一配置在不同调用路径上的行为不一致。

---

### 问题 1: IPv4 DNS lookup 仅在代理启用时初始化

**文件**: `electron/network.ts`

**问题**：  
原有实现中，IPv4 优先的 lookup 依赖代理 dispatcher 初始化流程。若用户启用了 `preferIpv4` 但没有启用代理，则 `getProxyDispatcher(settings)` 可能不会创建任何 dispatcher，也不会建立 `cachedDnsLookup`。这导致无代理场景下 IPv4 优先根本没有初始化，DNS 解析仍可能按系统默认顺序走 IPv6 优先，从而在 IPv6 不可达网络中触发 `fetch failed`。

```typescript
// 问题代码
const dispatcher = getProxyDispatcher(settings);
const dnsLookup = settings.preferIpv4 ? cachedDnsLookup : undefined;
const retries = clamp(settings.retryAttempts, 0, 10);
const timeoutMs = clamp(settings.timeout, 1_000, 300_000);
```

**修复**：  
第一次修复在 `networkFetch` 中显式补充了无代理场景下的 IPv4 lookup 初始化逻辑：当 `preferIpv4` 为真且 `cachedDnsLookup` 尚未建立时，直接使用 `dns.lookup(..., family: 4, verbatim: true)` 创建 IPv4-only lookup；当关闭 `preferIpv4` 时清理该缓存。这样至少保证了“无代理时 lookup 能被初始化”。

```typescript
// 修复代码
const dispatcher = getProxyDispatcher(settings);
// Ensure IPv4 DNS lookup is initialized when preferIpv4 is enabled,
// even without a proxy — getProxyDispatcher only sets it when proxy is active.
if (settings.preferIpv4 && !cachedDnsLookup) {
    cachedDnsLookup = (hostname, options, callback) => dns.lookup(hostname, { ...options, family: 4, verbatim: true }, callback);
} else if (!settings.preferIpv4 && cachedDnsLookup) {
    cachedDnsLookup = undefined;
}
const dnsLookup = settings.preferIpv4 ? cachedDnsLookup : undefined;
const retries = clamp(settings.retryAttempts, 0, 10);
const timeoutMs = clamp(settings.timeout, 1_000, 300_000);
```

**深入原因**：  
这是一个典型的初始化职责放错位置的问题。IPv4 偏好不应附属于代理功能，而应附属于“连接建立策略”。将其放在代理相关逻辑中，使得“无代理”这一正常路径绕过了必要初始化。

---

### 问题 2: 向原生 fetch 传递不受支持的 `dns` 选项，导致修复表面生效、实际无效

**文件**: `electron/network.ts`

**问题**：  
第一次修复虽然构造了 `dnsLookup`，但在发起请求时是通过 `dns: { lookup: dnsLookup }` 传递给 `fetch()`。这个选项不会被当前原生 `fetch` 路径实际消费，因此 IPv4 解析策略没有真正作用到连接建立过程。也就是说，代码中虽然写入了 lookup，但底层请求实现静默忽略了它。

```typescript
// 问题代码
const response = await fetch(url, {
    ...init,
    headers,
    dispatcher,
    dns: dnsLookup ? { lookup: dnsLookup } : undefined,
    signal: abortController.signal,
} as InternalRequestInit);
```

**修复**：  
第二次修复放弃依赖 `fetch` 的 `dns` 参数，改为使用 `undici.Agent`，在 `connect.lookup` 中显式调用 `dns.lookup(... family: 4 ...)`。随后将该 agent 作为 `dispatcher` 传入，使 DNS 解析控制真正进入 undici 的连接层。这是一个架构级别的正确修复：不再依赖无效参数，而是通过受支持的 dispatcher/agent 机制实现 IPv4-only 连接。

```typescript
// 修复代码
function getIpv4Agent(): Agent {
    if (!cachedIpv4Agent) {
        cachedIpv4Agent = new Agent({
            connect: {
                lookup: (hostname, options, callback) => {
                    dns.lookup(hostname, { ...options, family: 4, verbatim: true }, callback);
                },
            },
        });
    }
    return cachedIpv4Agent;
}
```

以及请求调用处：

```typescript
// 修复代码
const dispatcher = getDispatcher(settings);
const retries = clamp(settings.retryAttempts, 0, 10);
const timeoutMs = clamp(settings.timeout, 1_000, 300_000);
```

```typescript
// 修复代码
const response = await fetch(url, {
    ...init,
    headers,
    dispatcher,
    signal: abortController.signal,
} as InternalRequestInit);
```

**深入原因**：  
根因在于对运行时 API 边界理解不准确：  
- `fetch` 接口暴露的参数能力 ≠ 底层 undici 所有内部能力；
- 某些实现细节在类型层面可能“可传入”，但并不表示实际可用；
- 当一个参数被静默忽略时，系统不会显式失败，反而更容易形成误判。

---

### 问题 3: 网络策略未统一抽象，导致主请求路径与 SDK 包装路径行为不一致

**文件**: `electron/network.ts`

**问题**：  
在修复前，`wrapFetchWithProxy()` 仅从 `getProxyDispatcher(settings)` 获取代理 dispatcher。这意味着即便系统支持 `preferIpv4`，只要请求走的是包装后的 SDK fetch 路径而不是主 `networkFetch` 路径，IPv4 优先也不会被统一应用。

```typescript
// 问题代码
export function wrapFetchWithProxy(customFetch?: typeof fetch): typeof fetch {
    if (!customFetch) {
        return networkFetch;
    }

    return async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
        const settings = getNetworkSettings();
        const dispatcher = getProxyDispatcher(settings);

        // Add User-Agent if configured
        const headers = new Headers(init?.headers ?? undefined);
        if (settings.userAgent) {
            headers.set('User-Agent', settings.userAgent);
        }

        // Call the custom fetch with the proxy dispatcher
        return customFetch(input, {
            ...init,
            headers,
```

**修复**：  
第二次修复新增统一入口 `getDispatcher(settings)`，将“代理 dispatcher”与“IPv4-only agent”统一收敛为同一决策函数。随后 `networkFetch` 和 `wrapFetchWithProxy()` 均改为使用该函数，从而保证所有请求路径对网络设置的解释一致。

```typescript
// 修复代码
function getDispatcher(settings: NetworkSettings): Dispatcher | undefined {
    const proxyDispatcher = getProxyDispatcher(settings);
    if (proxyDispatcher) {
        return proxyDispatcher;
    }
    if (settings.preferIpv4) {
        return getIpv4Agent();
    }
    return undefined;
}
```

```typescript
// 修复代码
export function wrapFetchWithProxy(customFetch?: typeof fetch): typeof fetch {
    if (!customFetch) {
        return networkFetch;
    }

    return async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
        const settings = getNetworkSettings();
        const dispatcher = getDispatcher(settings);

        // Add User-Agent if configured
        const headers = new Headers(init?.headers ?? undefined);
        if (settings.userAgent) {
            headers.set('User-Agent', settings.userAgent);
        }

        // Call the custom fetch with the dispatcher (proxy or IPv4 agent)
        return customFetch(input, {
            ...init,
            headers,
```

**深入原因**：  
这是配置解释逻辑分散造成的问题。网络策略属于横切关注点，应在统一层下沉，而不是散落在不同调用入口中分别判断。否则，一旦新增设置项，很容易出现一处生效、一处失效的问题。

---

### 问题 4: 连接资源缓存存在生命周期管理需求

**文件**: `electron/network.ts`

**问题**：  
原实现中缓存的是 DNS lookup 函数：

```typescript
// 问题代码
let cachedDnsLookup:
    | ((hostname: string, options: dns.LookupOneOptions, callback: (err: NodeJS.ErrnoException | null, address: string, family: number) => void) => void)
    | undefined;
```

这种缓存没有连接资源生命周期问题，但在改为 `undici.Agent` 后，agent 是一个需要关闭的连接资源对象。如果继续沿用之前“仅置空引用”的思路，可能导致连接池和资源清理不完整。

**修复**：  
第二次修复引入 `cachedIpv4Agent`，并在 `disposeCachedDispatcher()` 中显式关闭该 agent，确保网络配置切换或缓存失效时不会遗留连接资源。

```typescript
// 修复代码
let cachedIpv4Agent: Agent | undefined;
```

```typescript
// 修复代码
if (cachedIpv4Agent) {
    const agent = cachedIpv4Agent;
    cachedIpv4Agent = undefined;
    agent
        .close()
        .catch(error => {
            console.warn('Failed to close IPv4 agent', error);
        })
        .finally(() => undefined);
}
```

**深入原因**：  
从“缓存纯函数”转向“缓存连接对象”后，系统资源模型发生了变化。若不同步更新清理逻辑，短期看似没有功能错误，长期可能形成连接泄漏、旧配置残留等隐患。

---

### 问题 5: 配置项新增后需要默认值、类型和 UI 全链路一致

**文件**: `src/components/settings/NetworkSettings.tsx`, `src/services/settingsApiService.ts`, `src/types/index.ts`, `src/locales/en.json`, `src/locales/ja.json`, `src/locales/zh.json`

**问题**：  
为了让用户能够显式启用 IPv4 优先，系统需要在设置模型、默认值、类型定义、UI 展示和多语言文案上完整接入该配置。若任一环节缺失，会导致配置无法持久化、类型不一致或界面不可见。

新增前，`AppSettings` 中没有 `preferIpv4` 字段，默认设置中也没有该值，设置页也没有对应控制项。

```typescript
// 问题代码
timeout: 30000,
retryAttempts: 3,
```

```typescript
// 问题代码
timeout: number;
retryAttempts: number;
userAgent?: string;
```

**修复**：  
第一次修复补全了配置项的全链路定义，包括：
- 类型增加 `preferIpv4?: boolean`
- 默认值设置 `preferIpv4: false`
- 设置界面新增复选框
- 中英文/日文文案说明其用途和使用场景

```typescript
// 修复代码
timeout: 30000,
retryAttempts: 3,
preferIpv4: false,
```

```typescript
// 修复代码
timeout: number;
retryAttempts: number;
userAgent?: string;
preferIpv4?: boolean;
```

```tsx
// 修复代码
<Card id="settings-network-ipv4" className="p-6">
    <h3 className="text-lg font-medium mb-4">{t('settings.network.preferIpv4')}</h3>
    <div className="space-y-4">
        <label className="flex items-center gap-3">
            <Checkbox checked={settings.network.preferIpv4 ?? false} onCheckedChange={checked => handleNetworkUpdate('preferIpv4', checked)} />
            <div>
                <span className="text-sm font-medium">{t('settings.network.preferIpv4')}</span>
                <p className="text-xs text-muted-foreground">{t('settings.network.preferIpv4Desc')}</p>
            </div>
        </label>
    </div>
</Card>
```

**深入原因**：  
功能修复如果缺乏配置暴露与用户说明，用户无法正确触发 workaround 或确认功能状态。尤其是网络兼容性类功能，更需要明确说明“何时应该开启”。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `d175a2e2` | fix: initialize IPv4 DNS lookup without proxy to fix Telegram fetch failures (#279) |
| `7916e6c2` | fix: use undici Agent for IPv4 preference instead of unsupported dns fetch option |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **Telegram 请求失败** | 高 | 在 IPv6 可解析但不可达的网络环境下，请求仍可能优先走 IPv6 并报 `fetch failed` |
| **网络设置失效** | 高 | 用户启用“优先使用 IPv4”后，在无代理场景下配置没有实际效果 |
| **AI/SDK 请求路径不一致** | 中 | 主请求与包装后的 SDK 请求对同一网络配置解释不同，导致部分服务仍受影响 |
| **排障复杂度增加** | 中 | 用户看到配置项存在且已开启，但问题未缓解，容易误判为服务端故障或代理问题 |
| **连接兼容性下降** | 中 | 对受 IPv6 路由质量影响较大的网络环境兼容性较差，影响国际服务访问稳定性 |

## 经验教训

### 1. 不要依赖“看起来可传”的参数，必须验证运行时是否真正生效

本次事故最关键的问题并不是“没有写代码”，而是“写了代码但底层没有执行”。`dns` 选项被传给了 `fetch`，从代码审查看似合理，但运行时并未真正生效。

对于网络栈、HTTP 客户端、底层连接器等基础设施代码，不能只基于类型签名或局部 API 文档判断能力，必须验证：
- 参数是否被当前运行时消费；
- 是否进入实际连接路径；
- 是否能通过集成测试观察到行为改变。

**行动项**: 为所有底层网络能力增加行为验证测试，而不是仅做参数存在性测试。

### 2. 横切配置必须统一下沉，避免多入口实现分叉

`preferIpv4` 是一个典型的全局网络策略，不应在 `networkFetch` 和 `wrapFetchWithProxy` 中分别实现。多入口实现会导致某些路径忘记接入、某些路径行为不同，最终形成难以定位的问题。

正确做法是将“根据设置决定 dispatcher”的逻辑下沉为统一函数，由所有请求路径复用。

**行动项**: 建立网络配置统一解析层，禁止在调用点直接拼装代理、DNS、超时等底层选项。

### 3. 初始化逻辑必须绑定真实职责，而不是附着在偶然路径上

IPv4 优先是连接策略，却被挂在代理初始化路径中，这是架构职责错位。只要某个条件分支绕过代理，配置就失效。

这类问题说明：初始化逻辑必须放在语义上正确的层级，例如“dispatcher 决策层”或“连接建立层”，而不是借用某个已有函数顺带完成。

**行动项**: 对所有“顺带初始化”的逻辑进行审查，拆分为明确职责的独立函数。

### 4. 从纯配置切换为连接对象缓存时，必须同步考虑生命周期管理

第二次修复将缓存对象从 `lookup function` 升级为 `undici.Agent`。这带来了额外的资源关闭责任。如果没有在缓存失效时显式 `close()`，未来可能形成连接残留或旧配置污染。

**行动项**: 为所有可缓存的连接型对象建立统一的创建、复用和销毁规范。

## 预防措施

### 短期
- [ ] 添加集成测试：验证在“启用 preferIpv4 + 无代理”场景下，DNS 解析与连接实际走 IPv4
- [ ] 添加回归测试：分别覆盖 `networkFetch` 与 `wrapFetchWithProxy` 两条请求路径
- [ ] 增加诊断日志：记录当前请求最终使用的 dispatcher 类型（默认 / proxy / ipv4-agent）
- [ ] 在网络设置页增加更明确提示，说明该选项主要用于“IPv6 可解析但不可达”的网络环境

### 长期
- [ ] 重构网络层：建立统一的 `dispatcher` 策略工厂，集中管理代理、IPv4 偏好、超时、重试和 User-Agent
- [ ] 建立基础设施 API 兼容性验证清单，所有底层能力变更必须经过“运行时行为验证”
- [ ] 增加端到端网络实验环境，模拟 IPv6 不可达、代理缺失、DNS 双栈等复杂场景
- [ ] 制定网络层代码评审规范，要求明确区分“类型允许传递”与“运行时真正支持”

## 相关文档

- `electron/network.ts` - 核心网络请求实现、dispatcher 选择逻辑、IPv4 Agent 管理
- `src/components/settings/NetworkSettings.tsx` - 网络设置页面，新增“优先使用 IPv4”开关
- `src/locales/en.json` - 英文网络设置文案
- `src/locales/ja.json` - 日文网络设置文案
- `src/locales/zh.json` - 中文网络设置文案
- `src/services/settingsApiService.ts` - 默认设置定义，新增 `preferIpv4` 默认值
- `src/types/index.ts` - 应用设置类型定义，新增 `preferIpv4` 字段