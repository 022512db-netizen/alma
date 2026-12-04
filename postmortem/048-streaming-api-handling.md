# Postmortem: 流媒体和API处理问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-048 |
| **严重级别** | P1 - 高 (影响核心用户体验) |
| **影响范围** | 所有使用AI流式生成功能的用户 |
| **发生时间** | 2026-02-07 |
| **持续时间** | 约 17 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

在AI流式生成过程中，系统存在两个严重的用户体验问题：

1. **流媒体挂起问题**：当API提供商配额耗尽或遇到内部错误时，尽管返回HTTP 200状态码，但流却不产生任何数据，导致用户界面无限显示加载状态，用户无法得到任何错误反馈或结果。

2. **滚动控制问题**：在AI流式生成期间，用户无法向上滚动查看历史消息，系统会强制将用户拉回到底部。这严重影响了用户在长对话中查看上下文的能力。

这两个问题共同导致了用户在使用AI生成功能时的严重体验问题，特别是在API配额受限或需要查看历史消息的场景下。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01:56:57 | 修复流式生成期间的滚动控制问题 | `b93e796` |
| 02:13:25 | 修复API配额耗尽时的流媒体挂起问题 | `aba755c` |

## 根因分析

### 问题 1: 流媒体挂起导致无限加载

**文件**: `electron/anthropic-api.ts`, `electron/responses-api.ts`, `electron/network.ts`

**问题**：当API提供商在建立连接后配额耗尽或遇到内部错误时，流不会产生任何数据块，导致 `for-await` 循环无限等待。

```typescript
// 问题代码 - anthropic-api.ts
for await (const chunk of stream) {
    // 如果stream永不产生数据，这里会无限等待
    if (chunk.usage) {
        inputTokens = chunk.usage.prompt_tokens;
        outputTokens = chunk.usage.completion_tokens;
    }
    // ...
}

// 问题代码 - responses-api.ts  
for await (const chunk of stream) {
    // 同样的无限等待问题
    if (chunk.usage) {
        responseObject.usage = {
            input_tokens: previousInputTokens + chunk.usage.prompt_tokens,
            // ...
        };
    }
    // ...
}
```

**修复**：实现了基于超时的流块检测机制，在90秒内没有收到数据时抛出明确的错误。

```typescript
// 修复代码 - network.ts
export class StreamChunkTimeoutError extends Error {
    constructor(timeoutMs: number) {
        super(`Stream stalled: no data received for ${Math.round(timeoutMs / 1000)}s. This may indicate the API provider has run out of quota or encountered an internal error.`);
        this.name = 'StreamChunkTimeoutError';
    }
}

export async function* withStreamChunkTimeout<T>(
    source: AsyncIterable<T>,
    timeoutMs: number = DEFAULT_STREAM_CHUNK_TIMEOUT_MS
): AsyncGenerator<T> {
    const iterator = source[Symbol.asyncIterator]();

    while (true) {
        let timeoutId: ReturnType<typeof setTimeout> | undefined;
        try {
            const result = await Promise.race([
                iterator.next(),
                new Promise<never>((_, reject) => {
                    timeoutId = setTimeout(() => reject(new StreamChunkTimeoutError(timeoutMs)), timeoutMs);
                }),
            ]);

            if (result.done) {
                return;
            }
            yield result.value;
        } finally {
            if (timeoutId !== undefined) {
                clearTimeout(timeoutId);
            }
        }
    }
}

// 修复代码 - anthropic-api.ts
for await (const chunk of withStreamChunkTimeout(stream)) {
    // 现在有超时保护
}

// 修复代码 - responses-api.ts
for await (const chunk of withStreamChunkTimeout(stream)) {
    // 现在有超时保护
}
```

### 问题 2: 流式生成期间强制滚动到底部

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：原有的自动滚动逻辑使用 `stableAwayCount` 来检测用户向上滚动，但在流式内容增长时这个计数器会被重置，导致用户无法向上滚动。

```typescript
// 问题代码
let lastScrollSize = virtuaRef.current?.scrollSize ?? 0;
let stableAwayCount = 0;
const STABLE_AWAY_THRESHOLD = 10;

// 检测用户滚动逻辑有缺陷
if (viewportSize > 0 && distanceFromBottom > AT_BOTTOM_THRESHOLD && currentScrollSize <= lastScrollSize) {
    stableAwayCount++;
    if (stableAwayCount >= STABLE_AWAY_THRESHOLD) {
        return; // 只有在计数达到阈值时才停止自动滚动
    }
} else {
    stableAwayCount = 0; // 内容增长时重置计数器，导致无法向上滚动
}
```

**修复**：改用基于滚动偏移量的检测方法，立即响应用户的向上滚动行为。

```typescript
// 修复代码
let userScrolledAway = false;
let lastScrollOffset = virtuaRef.current?.scrollOffset ?? 0;

// 检测用户向上滚动：滚动偏移量减少且不在底部
if (viewportSize > 0 && distanceFromBottom > AT_BOTTOM_THRESHOLD && currentScrollOffset < lastScrollOffset - 2) {
    userScrolledAway = true;
    lastScrollOffset = currentScrollOffset;
    animationFrameId = requestAnimationFrame(checkAndScroll);
    return; // 立即停止自动滚动
}

// 用户滚动回底部时恢复自动滚动
if (userScrolledAway) {
    if (isAtBottomRef.current) {
        userScrolledAway = false;
        lastScrollOffset = vlist.scrollOffset;
    }
    animationFrameId = requestAnimationFrame(checkAndScroll);
    return;
}
```

### 问题 3: ReadableStream 处理缺乏超时保护

**文件**: `electron/anthropic-api.ts` (runAnthropicStreamViaResponses函数)

**问题**：直接调用 `reader.read()` 没有超时保护。

```typescript
// 问题代码
const { done, value } = await reader.read();
```

**修复**：使用封装的超时读取函数。

```typescript
// 修复代码
const { done, value } = await readWithTimeout(reader);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b93e796` | 修复流式生成期间的滚动控制问题，允许用户向上滚动查看历史消息 |
| `aba755c` | 防止API配额耗尽时流媒体挂起，添加90秒超时检测机制 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **界面卡死** | 严重 | API配额耗尽时出现无限加载状态 |
| **用户体验受损** | 高 | 无法在AI生成期间查看历史消息 |
| **缺乏错误反馈** | 中 | 用户无法了解API配额耗尽的真实原因 |
| **操作受限** | 中 | 强制滚动到底部限制了用户的自由浏览 |

## 经验教训

### 1. 异步流处理必须有超时机制

在处理外部API的流式响应时，不能假设流会正常产生数据。网络问题、配额限制、服务器错误都可能导致流挂起。

**行动项**: 为所有流式API调用添加超时检测机制。

### 2. 自动滚动逻辑应该尊重用户意图

自动滚动功能应该能够准确检测用户的主动操作，避免与用户意图冲突。基于状态变化的检测比基于计数器的检测更可靠。

**行动项**: 审查所有自动UI行为，确保用户控制权的优先级。

### 3. 错误处理应该提供明确的反馈

当系统遇到外部服务问题时，应该给用户提供清晰、可操作的错误信息，而不是让界面处于不确定状态。

**行动项**: 完善所有外部API调用的错误处理和用户反馈机制。

## 预防措施

### 短期

- [ ] 为所有流式API端点添加超时检测
- [ ] 测试不同API配额耗尽场景下的用户体验
- [ ] 验证所有自动滚动行为在内容动态变化时的表现

### 长期

- [ ] 建立统一的流式处理框架，内置超时和错误处理
- [ ] 实现更智能的滚动行为检测算法
- [ ] 添加API配额监控和预警机制

## 相关文档

- `electron/anthropic-api.ts` - Anthropic API流处理逻辑
- `electron/responses-api.ts` - 响应API流处理逻辑  
- `electron/network.ts` - 网络工具函数和超时处理
- `src/components/VirtualizedMessageList.tsx` - 虚拟化消息列表滚动控制
- `.gitignore` - 忽略测试快照文件