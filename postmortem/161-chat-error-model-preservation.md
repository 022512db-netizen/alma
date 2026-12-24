# Postmortem: 聊天生成错误与模型选择修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-161 |
| **严重级别** | P1 - 高 (用户体验与调试能力受损) |
| **影响范围** | 所有进行 AI 对话并遇到生成错误，或在多线程/刷新后使用自定义模型的用户 |
| **发生时间** | 2026-07-20 22:58 ~ 2026-07-20 23:36 |
| **持续时间** | 约 38 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

用户在与 AI 对话时面临两类直接影响体验的问题：

1. **生成错误信息不透明**：当 AI 服务商（Provider）返回上游错误（如速率限制、服务过载、网关不可达）时，前端仅能展示笼统的“生成失败”或简略的 HTTP 状态码，缺乏具体的错误类型、提供商错误代码以及详细的诊断消息。更严重的是，在流式传输（SSE）场景下发生的错误，其嵌套在 `metadata.raw` 中的提供商回调信息被完全丢弃，导致用户和排查人员无法定位真实原因。

2. **模型选择意外丢失**：用户在 Composer 中手动切换模型后，某些来自服务端的线程元数据同步（如 SWR 缓存更新、重新生成等只改变 `isGenerating` 状态的操作）会错误地将模型回退到线程持久化存储中的旧值，从而覆盖了用户的即时选择，造成“模型突然变了”的困惑。

上述问题组合在一起，使出现错误的对话不仅难以自愈，且诊断信息缺失，延长了问题排查周期，直接损害了用户信任。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-20 22:58 | 引入结构化错误暴露与模型保留机制 | `48671875` |
| 2026-07-20 23:36 | 补全流式传输错误细节提取与展示 | `aed924d0` |

## 根因分析

### 问题 1: 服务端生成错误以纯文本形式发送，丢失结构化诊断信息

**文件**: `electron/server.ts`

**问题**：在捕获到生成错误后，代码直接调用 `formatGenerationError` 将错误对象转化为字符串，并通过 `BroadcastMessage` 发送给前端。字符串无法承载结构化的 `statusCode`、`type`、`code`、`retryable` 以及 `responseBody` 等关键字段，导致前端只能展示一段扁平文本，且无法从中提取必要信息进行 UI 优化（如显示重试按钮、提示速率限制）。

```typescript
// 问题代码 - electron/server.ts (旧版)
const errorText = this.formatGenerationError(errorToFormat);
// ...
{
    threadId,
    model,
    error: errorText,  // 仅纯文本
}
```

**修复**：引入 `toPublicGenerationError` 函数将原始错误转换为安全的 `PublicGenerationError` 结构体，并在广播消息中同时传递 `details` 对象，使前端获得完整的可操作错误信息。

```typescript
// 修复代码 - electron/server.ts (提交 48671875 后)
const publicError = toPublicGenerationError(errorToFormat);
// ...
{
    threadId,
    model,
    providerId,
    error: publicError.message,
    details: publicError,
}
```

### 问题 2: 未提取嵌套的 SSE 提供商错误

**文件**: `electron/generation-error.ts`

**问题**：当 AI SDK 返回一个包含 `metadata.raw` 的扁平 SSE 错误时，原有的 `parseProviderError` 只检查了最外层的 `error` 字段，忽略了 `metadata.raw` 中序列化的 JSON 字符串，而这些字符串往往包含更有价值的提供商错误提示（如“Kimi 服务暂时过载”）。用户在前端看到的仍然是上游的笼统消息。

```typescript
// 问题代码 (简化的原实现)
function parseProviderError(value: unknown): { message?: string; type?: string; code?: string } {
    const root = asRecord(value);
    const error = asRecord(root?.error) ?? root;
    return {
        message: optionalString(error?.message),
        type: optionalString(error?.type),
        code: optionalString(error?.code),
    };
}
```

**修复**：在 `toPublicGenerationError` 中增加对 SSE 错误直接带有 `error`/`type`/`code` 属性的处理路径，并在 `parseProviderError` 中递归解析 `metadata.raw`（最大深度2），确保嵌套的提供商错误消息被提升为主要错误消息。同时新增单元测试验证该行为。

```typescript
// 修复代码 - electron/generation-error.ts (提交 aed924d0 后)
function parseProviderError(value: unknown, depth = 0): { message?: string; type?: string; code?: string } {
    const root = asRecord(value);
    const error = asRecord(root?.error) ?? root;
    const metadata = asRecord(error?.metadata);
    let nested: { message?: string; type?: string; code?: string } = {};
    if (depth < 2 && typeof metadata?.raw === 'string') {
        try {
            nested = parseProviderError(JSON.parse(metadata.raw), depth + 1);
        } catch { /* keep outer fields */ }
    }
    return {
        message: nested.message ?? optionalString(error?.message),
        type: nested.type ?? optionalString(error?.type),
        code: nested.code ?? optionalString(error?.code),
    };
}
// ...并在 toPublicGenerationError 中增加 SSE 直接路径
const hasDirectProviderPayload = 'error' in record || 'type' in record || 'code' in record || 'metadata' in record;
if (hasDirectProviderPayload) {
    const directError = parseProviderError(record);
    providerMessage ??= directError.message;
    type ??= directError.type;
    code ??= directError.code;
}
```

### 问题 3: 前端模型选择被 SWR 缓存数据覆盖

**文件**: `src/components/ChatLayout.tsx`

**问题**：在 `ChatLayout` 中，`selectedModel` 既用于反映用户的即时选择，也用于被持久化模型的 SWR 响应更新。当线程元数据（仅包含 `model` 字段的 SWR 补丁）到达时，代码无条件执行 `setSelectedModel(swrThread.model)`，导致以下场景出现：
- 用户在线程 A 中手动切换模型为 `gpt-5`，随后触发一次重新生成（`isGenerating` 变为 true），SWR 收到该线程旧模型 `claude-4` 的缓存数据，模型选择被瞬间覆盖为旧值。
- 多线程切换时，其他线程的模型数据可能与当前线程的覆盖逻辑冲突。

```typescript
// 问题代码 - ChatLayout.tsx (旧版)
if (swrThread.model) {
    setSelectedModel(swrThread.model);  // 无条件覆盖
}
```

**修复**：引入 `shouldSyncThreadModelSelection` 决策函数，结合当前活跃线程 ID、用户是否在**同一线程**中进行过显式覆盖（通过 `userModelOverrideThreadIdRef` 跟踪）、以及 SWR 数据是否为权威快照（`isGenuineFetch`）等信息，决定是否允许同步模型值。同时使用 `useRef` 记录最新状态，避免闭包陷阱。

```typescript
// 修复代码 - ChatLayout.tsx (提交 48671875 后)
const selectedModelRef = useRef(selectedModel);
const selectedModelThreadIdRef = useRef(threadId);
const userModelOverrideThreadIdRef = useRef<string>();
selectedModelRef.current = selectedModel;

// ...
if (
    shouldSyncThreadModelSelection({
        activeThreadId: threadId,
        selectionThreadId: selectedModelThreadIdRef.current,
        currentSelection: selectedModelRef.current,
        incomingModel: swrThread.model,
        isAuthoritativeSnapshot: isGenuineFetch,
        hasUserOverride: userModelOverrideThreadIdRef.current === threadId,
    })
) {
    selectedModelRef.current = swrThread.model;
    selectedModelThreadIdRef.current = threadId;
    userModelOverrideThreadIdRef.current = undefined;
    setSelectedModel(swrThread.model);
}

// 同时在 handleModelChange 中标记覆盖
const handleModelChange = useCallback((modelId: string) => {
    // ...
    selectedModelRef.current = modelId;
    selectedModelThreadIdRef.current = threadId;
    userModelOverrideThreadIdRef.current = threadId;
    setSelectedModel(modelId);
}, [recordModelUsage, threadId]);
```

### 问题 4: 前端错误展示缺少上下文（提供商与模型信息）

**文件**: `src/lib/generationError.ts`

**问题**：错误详情格式化时，未显示模型和提供商信息，当用户使用多模型或多个提供商时，难以判断错误发生在哪个通道。

**修复**：在格式化逻辑中加入 `Provider`、`Model`（去除前缀后的简短名称）字段的展示，并在没有 HTTP 状态、错误类型和代码时追加一条说明，提示上游流没有提供诊断信息。消息格式变为“具体错误消息\nProvider xxx · Model yyy · HTTP xxx · type · code”。

```typescript
// 修复代码片段 - src/lib/generationError.ts (提交 aed924d0)
const provider = data.providerId?.trim();
const model = data.model?.includes(':') ? data.model.slice(data.model.indexOf(':') + 1) : data.model?.trim();
const metadata = [
    provider ? `Provider ${provider}` : undefined,
    model ? `Model ${model}` : undefined,
    details.statusCode !== undefined ? `HTTP ${details.statusCode}` : undefined,
    details.type,
    details.code,
].filter(Boolean).join(' · ');
// ...
if (data.details && details.statusCode === undefined && !details.type && !details.code) {
    lines.push('The upstream stream did not provide an HTTP status, error type, or error code.');
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `48671875` | fix(chat): preserve selected model and expose provider errors |
| `aed924d0` | fix(chat): expose streaming provider error details |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **错误信息不透明** | 高 | 无法从生成失败消息中判断是速率限制、服务过载还是其他提供商问题，无法自助排查或切换模型 |
| **流式错误信息丢失** | 高 | 上游提供的具体过载或维护信息被吞没，用户看到的是无意义的通用错误 |
| **模型选择意外重置** | 高 | 手动切换的模型在重新生成或缓存同步时被覆盖为旧模型，导致生成结果与预期不符 |
| **诊断上下文缺失** | 中 | 错误消息未显示当前使用的提供商和模型，多提供商用户难以定位问题源 |
| **调试效率低下** | 中 | 开发者在收到用户反馈时无法从日志中快速定位具体错误类型和状态码 |

## 经验教训

### 1. 错误信息应自始至终保持结构化传递

将后端错误对象直接序列化为字符串再抛给前端是一种常见的反模式。这会导致后续任何需要智能处理错误（如重试、切换模型、展示操作提示）的功能都必须重新解析字符串，极易丢失信息和引入不兼容。应当建立**安全的结构化错误传递通道**，在后端使用 `toPublicGenerationError` 提取非敏感的诊断字段，并原样传递到渲染进程。

**行动项**: 审查所有后端向渲染进程发送广播消息的地方，确保错误、警告等状态信息均以结构化 JSON 而非纯字符串传递。

### 2. 前端状态同步必须区分“用户意图”与“系统缓存”

SWR 或 WebSocket 推送的元数据更新经常会与用户的即时操作发生冲突。直接覆盖本地状态将导致瞬时的数据回退。正确的做法是通过 ref 跟踪用户的显式修改意图，并仅在满足特定条件（如同一个线程、用户未手动覆盖、数据来自权威快照）时才允许同步。

**行动项**: 制定全局的“前端状态写模型”规范，对每个可变状态明确划分“用户操作写入”、“服务端同步写入”、“派生状态”，并开发通用的保护 hooks 或中间件。

### 3. 单元测试必须覆盖错误路径与边界解析

本次修复中，虽然最初补充了 `toPublicGenerationError` 的测试用例，但 SSE 嵌套错误的解析直到实际发生时才被发现缺失。这表明**错误解析逻辑必须有充分的变异测试**，覆盖扁平错误、带 `data` 错误、带 `responseBody` 错误、带 `metadata.raw` 的 SSE 错误，以及各种组合情况。

**行动项**: 为所有错误解析、格式化工具建立基于场景的参数化测试，每发现一种新的错误形态就补充一条测试。

## 预防措施

### 短期
- [ ] 为 `toPublicGenerationError` 添加完整的混沌测试，覆盖 AI SDK 已知的所有错误结构。
- [ ] 在 `ChatLayout` 中增加“模型选择是否被意外覆盖”的日志告警，监控线上是否有残余回退问题。
- [ ] 审查所有通过 SWR 同步的状态字段，确认是否存在类似的覆盖风险。

### 长期
- [ ] 将错误通信从 `BroadcastMessage` 升级为强类型的合约，使用 TypeScript 枚举定义所有可预期的错误场景和提供商错误码。
- [ ] 实现全局的“用户临时代理状态”管理层，将用户操作（模型选择、参数调整）与服务端同步状态解耦，避免直接覆盖。
- [ ] 在 E2E 测试中增加“切换模型后重新生成”以及“模拟各种 Provider 错误”的自动化场景，防止回归。

## 相关文档

- `electron/generation-error.ts` - 服务端错误结构提取与脱敏逻辑（新增）
- `electron/generation-error.test.ts` - 服务端错误提取的单元测试（新增）
- `electron/server.ts` - 生成执行主流程，改为使用结构化的 publicError
- `src/lib/generationError.ts` - 前端错误格式化与展示逻辑（新增）
- `src/lib/generationError.test.ts` - 前端格式化逻辑的单元测试（新增）
- `src/components/ChatLayout.tsx` - 主要前端聊天布局，包含模型选择保留逻辑
- `src/pages/Chat.tsx` - 聊天页面入口，涉及生成错误数据的展示
- `src/pages/QuickChat.tsx` - 快速聊天组件，同样受影响
- `src/types/chat.ts` - BroadcastMessage 类型定义，增加了 providerId 和 details 字段
- `src/lib/threadModelSelection.ts` - 模型选择同步决策逻辑（新增）