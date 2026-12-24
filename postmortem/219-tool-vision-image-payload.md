# Postmortem: 工具视觉与图像载荷处理

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-219 |
| **严重级别** | P1 - 高（核心视觉能力失效，存在会话不可恢复风险） |
| **影响范围** | 所有使用 Read、Screenshot、Browser Screenshot 或 MCP 图像/音频返回的线程；无法访问 models.dev 的离线/隔离主机；存储历史 `image-data`/`file-data` 载荷的线程 |
| **发生时间** | 2026-09-10 |
| **持续时间** | 约 3 小时 20 分钟（从首个修复 11:32:51 到最后一个修复 14:53:55） |
| **修复 Commits** | 3 个 |

## 事故描述

本次事故由多个相互关联的图像载荷处理缺陷共同造成，最终表现为两类严重后果：

1. **文本模型被内联图像直接“毒害”线程**：Read、Screenshot、Browser Screenshot 在 `toModelOutput` 阶段无条件生成图像内容块。当模型不具备视觉能力、或视觉能力未知时，提供方会把 base64 图像数据当作纯文本输入，提示词在一个原子 tool-result part 中膨胀约 10 倍，且压缩器无法拆分。后续该线程的每次请求都会以 502 或 socket hang up 失败，线程永久不可恢复。一次基准测试中两个 FrontierHarness 任务因此丢失：一个烧光全部预算，另一个报告成功但产出从未写入。

2. **无法访问 models.dev 的主机上，视觉能力被静默关闭**：`vision` 能力由提示变为门控后，`DEFAULT_CAPABILITIES` 中 `vision` 未定义。离线、隔离或出口白名单主机无法从 models.dev 获取能力时，GPT-4o、Claude、Gemini 等明显支持视觉的模型会被误判为“不可见”，Read/Screenshot/Browser Screenshot 全部拒绝加载图片。此外，`fetchCapabilitiesFromApi()` 失败后未记录失败状态，导致每个 turn 都重新发起注定失败的 10 秒网络请求，严重阻塞关键路径。

同时，Read 和 MCP 客户端仍发送 AI SDK v6 已弃用的 flat `image-data` / `file-data` 形态，`toolResultCleaner` 的二进制保护集合未包含新 `file` 形态，存在将 base64 载荷当作普通文本压缩、改写，进而永久污染线程的风险。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-10 11:32:51 | fix(tools): never inline images for a model that cannot see them | `9604ba55` |
| 2026-09-10 14:34:57 | fix(capabilities): stop re-awaiting a fetch that just failed, and keep vision on when models.dev is unreachable | `48a7ddea` |
| 2026-09-10 14:53:55 | fix(tools): emit the current AI SDK file part, and stop walking binary payloads | `abe82e88` |

## 根因分析

### 问题 1: models.dev 请求失败后缺少退避机制，阻塞每次能力解析

**文件**: `electron/model-capabilities.ts`

**问题**：当 models.dev 不可达时，`fetchCapabilitiesFromApi()` 捕获错误后仅打印日志，`capabilitiesCache` 仍为 `null`。后续每次调用 `ensureCacheLoaded()` 都会进入“完全没有缓存，必须等待 fetch”的分支，重新发起一个注定失败的 10 秒网络请求。这些请求正处于 turn 的关键路径上。一次 30-task benchmark 记录到 1,424 条重复失败日志，每条都对应一次被等待的网络往返。

```typescript
// 问题代码：失败后无任何状态记录
async function fetchCapabilitiesFromApi(): Promise<void> {
    // ...
    } catch (error) {
        console.error('[ModelCapabilities] Failed to fetch capabilities from API:', error);
        // Keep existing cache if fetch fails
    }
}

async function ensureCacheLoaded(): Promise<void> {
    // ...
    // capabilitiesCache 为 null 时，每次都会走到这里重新等待失败请求
    if (capabilitiesCache) {
        // ...
    } else {
        await fetchCapabilitiesFromApi();
    }
}
```

**修复**：引入 `lastFetchFailureAt` 和 5 分钟退避。失败后立即让调用方回退到启发式能力判断，五分钟内不再重复请求；成功后再清零失败时间。

```typescript
// 修复代码：记录失败并退避
const FETCH_RETRY_BACKOFF_MS = 5 * 60 * 1000; // 5 minutes between failed attempts

async function fetchCapabilitiesFromApi(): Promise<void> {
    // ...
    } catch (error) {
        const firstFailure = lastFetchFailureAt === 0;
        lastFetchFailureAt = Date.now();
        if (firstFailure) {
            console.error('[ModelCapabilities] Failed to fetch capabilities from API:', error);
            console.warn(`[ModelCapabilities] Falling back to heuristics; will not retry for ${FETCH_RETRY_BACKOFF_MS / 1000}s.`);
        } else {
            console.warn('[ModelCapabilities] models.dev still unreachable; still using heuristics.');
        }
    }
}

async function ensureCacheLoaded(): Promise<void> {
    // ...
    if (lastFetchFailureAt !== 0 && now - lastFetchFailureAt < FETCH_RETRY_BACKOFF_MS) {
        return;
    }
    // ...
}
```

### 问题 2: 离线环境下 `vision` 未定义，视觉模型被误关图像门

**文件**: `electron/model-capabilities.ts`

**问题**：`vision` 能力已从“提示”变为“门控”，但 `DEFAULT_CAPABILITIES` 中 `vision` 未定义。当无法访问 models.dev，且没有 DB 缓存或硬编码条目时，GPT-4o、Claude、Gemini 等明显支持视觉的模型会得到 `vision: undefined`。`modelCanSeeImages()` 将 `undefined` 视为“不可见”，导致所有图像工具静默拒绝加载图片。

```typescript
// 问题代码：未知模型直接返回默认能力，默认能力没有 vision
export async function getModelCapabilities(modelId: string, providerType?: string) {
    // ...
    return applyCapabilityOverrides(modelId, DEFAULT_CAPABILITIES);
}
```

**修复**：增加基于模型名称的视觉能力推断作为最后手段。仅在没有任何权威来源（硬编码、models.dev、DB）提供 `vision` 时使用，不覆盖显式 `false`。

```typescript
// 修复代码：从模型名保守推断 vision
const VISION_MODEL_NAME_PATTERN =
    /(?:gpt-4o|gpt-4\.1|gpt-4-turbo|gpt-4-vision|gpt-5|claude-3|claude-4|claude-opus|claude-sonnet|claude-haiku|gemini-(?:1\.5|2|3)|llama-?3\.2-vision|pixtral|qwen[\w.-]*-?vl|internvl|llava)/i;

function inferVisionFromModelId(modelId: string): boolean | undefined {
    return VISION_MODEL_NAME_PATTERN.test(modelId) ? true : undefined;
}

function withInferredVision(modelId: string, capabilities: ModelCapabilities): ModelCapabilities {
    if (capabilities.vision !== undefined) return capabilities;
    const inferred = inferVisionFromModelId(modelId);
    return inferred === undefined ? capabilities : { ...capabilities, vision: inferred };
}
```

### 问题 3: 图像工具在 `toModelOutput` 阶段未校验模型视觉能力

**文件**: `electron/tools/browser.ts`, `electron/tools/read.ts`, `electron/tools/screenshot.ts`, `electron/tools/toolHooks.ts`

**问题**：此前三个图像相关工具在 `toModelOutput` 中无条件生成图像内容块。对文本-only 模型来说，提供方将 base64 数据当纯文本接收，prompt 在一个原子 tool-result part 中膨胀约 10 倍，压缩器无法拆分。后续每个 turn 都失败。更危险的是，历史图像 replay 同样受影响：用户在视觉模型上捕获图片后切换为文本模型，历史数据会被重新回放并再次污染线程。

```typescript
// 问题代码（以 browser.ts 为例）：没有视觉能力检查
toModelOutput: ({ output: result }) => {
    if (result.success && result.image_base64) {
        return {
            type: 'content' as const,
            value: [
                { type: 'text', text: '...' },
                { type: 'image-data', data: result.image_base64, mediaType: 'image/png' },
            ],
        };
    }
}
```

**修复**：新增 `modelCanSeeImages()` 作为所有图像产生工具的统一门控。在 `toModelOutput` 中检查，而不是只在 `execute` 中检查，以覆盖模型切换后的历史 replay。未知能力按“不可见”处理。

```typescript
// 修复代码：browser.ts
toModelOutput: ({ output: result }) => {
    if (result.success && result.image_base64) {
        if (!modelCanSeeImages()) {
            return {
                type: 'text' as const,
                value: `Browser screenshot (${result.width}x${result.height}) - ${result.title} (${result.url})\n[image not loaded: the current model has no vision capability]`,
            };
        }
        return {
            type: 'content' as const,
            value: [
                // ...
            ],
        };
    }
}
```

```typescript
// 修复代码：toolHooks.ts
export function modelCanSeeImages(): boolean {
    return toolHooksContext.getContext()?.visionInput === true;
}
```

```typescript
// 修复代码：read.ts 中同样在 toModelOutput 检查
if (!modelCanSeeImages()) {
    return {
        type: 'text' as const,
        value: `${output.content ?? ''}\n[image not loaded: the current model has no vision capability]`.trim(),
    };
}
```

### 问题 4: Read 工具缺少跨平台字节上限，macOS 专属 `sips` 不可用时失效

**文件**: `electron/tools/read.ts`

**问题**：原实现仅依赖 1600px 降采样，而该降采样通过 `/usr/bin/sips` 执行，只在 macOS 上存在。非 Mac 平台上 probe 抛出异常，`needsResize` 基于零尺寸计算出 `false`，因此广告中的 1600px 上限静默失效，图像会以原始大小内联。没有任何字节级限制。

```typescript
// 问题代码：只依赖 sips 的 1600px 降采样，没有字节上限
const MAX_IMAGE_LONGEST_SIDE = 1600;

const base64 = bytes.toString('base64');
// ...
return {
    content,
    is_image: true,
    image_base64: base64,
    mime_type: finalMime,
    width: finalW || undefined,
    height: finalH || undefined,
};
```

**修复**：新增 `MAX_IMAGE_BYTES = 1_500_000`。字节上限独立于任何 resize，作为不变量；resize 只是优化。超过限制时返回可操作文本，而不是内联图像。

```typescript
// 修复代码：字节上限独立于平台优化
const MAX_IMAGE_BYTES = 1_500_000;

const descriptor = `Image ${resolved}: ${dimsNote}, ${finalMime}, ${sizeKB}KB${resizeNote}.`;
const refuse = (reason: string) => ({ content: `${descriptor}\n${reason}` });

if (!modelCanSeeImages()) {
    return refuse(
        'NOT LOADED: the model running this turn has no vision capability ...'
    );
}

if (bytes.byteLength > MAX_IMAGE_BYTES) {
    const capKB = (MAX_IMAGE_BYTES / 1024).toFixed(0);
    return refuse(
        `NOT LOADED: exceeds the ${capKB}KB per-image cap` +
            (needsResize ? '' : ' and could not be downscaled on this platform') +
            '. Resize or crop it first (e.g. with ImageMagick/ffmpeg/Python) and Read the smaller file.'
    );
}

return {
    content: descriptor,
    is_image: true,
    image_base64: bytes.toString('base64'),
    // ...
};
```

### 问题 5: Read 与 MCP 客户端继续发送已弃用的 flat 图像载荷

**文件**: `electron/mcp-client.ts`, `electron/tools/read.ts`

**问题**：AI SDK v6 已弃用 flat `image-data` / `file-data` 形态，推荐使用 `file` + 带标数据 `{ type: 'data', data }`。SDK 对每个请求警告一次。Screenshot 和 Browser 已迁移，但 MCP 客户端和 Read 未迁移，一次 30-task benchmark 产生 82 个 warning。

```typescript
// 问题代码：MCP 客户端
parts.push({ type: 'image-data', data: c.data, mediaType: c.mimeType });
parts.push({ type: 'file-data', data: c.data, mediaType: c.mimeType });

// 问题代码：Read
{ type: 'image-data' as const, data: output.image_base64, mediaType: output.mime_type }
```

**修复**：迁移到当前 `file` 形态，带标数据嵌套到 `data` 字段。

```typescript
// 修复代码：MCP 客户端
parts.push({ type: 'file', data: { type: 'data', data: c.data }, mediaType: c.mimeType });

parts.push({
    type: 'file',
    data: { type: 'data', data: res.blob },
    mediaType: res.mimeType,
    filename: res.uri,
});

// 修复代码：Read
{ type: 'file' as const, data: { type: 'data' as const, data: output.image_base64 }, mediaType: output.mime_type }
```

### 问题 6: `toolResultCleaner` 二进制保护集合未包含 `file` 形态

**文件**: `electron/tools/toolResultCleaner.ts`

**问题**：`toolResultCleaner` 通过 `BINARY_CONTENT_BLOCK_TYPES` 保护二进制内容块，避免递归进入 base64 载荷并将其当作普通文本压缩。新 `file` 形态不在集合中，导致已经迁移到 `file` 的 Screenshot 和 Browser 产出的载荷未受保护。如果 cleaner 改写 base64，提供方会在后续每个 turn 拒绝请求，线程永久楔死（历史 P0 事故 0c1678ef）。

```typescript
// 问题代码：缺少 file 形态
const BINARY_CONTENT_BLOCK_TYPES = new Set([
    'image', // MCP spec
    'audio', // MCP spec
    'image-data', // AI SDK v6
    'file-data', // AI SDK v6
]);
```

**修复**：加入 `file`，同时保留已弃用的 flat 名称，以兼容数据库中的历史行。

```typescript
// 修复代码：加入当前 file 形态，保留弃用形态兼容历史行
const BINARY_CONTENT_BLOCK_TYPES = new Set([
    'image', // MCP spec
    'audio', // MCP spec
    'file', // AI SDK, current
    'image-data', // AI SDK, deprecated -- still present in stored rows
    'file-data', // AI SDK, deprecated -- still present in stored rows
]);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `9604ba55` | fix(tools): never inline images for a model that cannot see them |
| `48a7ddea` | fix(capabilities): stop re-awaiting a fetch that just failed, and keep vision on when models.dev is unreachable |
| `abe82e88` | fix(tools): emit the current AI SDK file part, and stop walking binary payloads |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **会话不可恢复** | 严重 | 文本-only 或视觉能力未知的模型收到内联图像后，prompt 膨胀，后续所有 turn 502/socket hang up，整条线程作废 |
| **视觉能力静默失效** | 高 | 无法访问 models.dev 时，GPT-4o、Claude、Gemini 等视觉模型被误判为不可见，图像工具拒绝加载图片 |
| **性能严重阻塞** | 高 | models.dev 不可达时，每个 turn 都重复等待 10 秒的注定失败请求；单次基准测试记录 1,424 次重复失败 |
| **历史载荷损坏风险** | 严重 | `toolResultCleaner` 未保护 `file` 形态，base64 载荷可能被改写，导致线程永久污染 |
| **非 macOS 平台大图失控** | 高 | sips 不可用时 1600px 降采样静默失效，大图可以不受字节限制直接进入上下文 |
| **日志噪声** | 中 | 弃用 flat shape 产生大量 SDK warning，单次 30-task benchmark 达 82 次，掩盖真实问题 |

## 经验教训

### 1. 外部能力接口必须有失败退避和降级路径

一次关键外部请求失败不应让每个后续调用都重新为同一个注定失败的请求买单。失败必须被记录，并在一定周期内退避；调用方应立即回退到本地启发式或缓存，而不是阻塞等待。

**行动项**: 审查所有外部能力或配置拉取路径，统一实现断路器 / 退避 / 降级模式，并添加失败状态日志与指标。

### 2. 能力门控在“未知”状态下必须默认失败关闭

`visionInput` 为 `undefined` 时不能假设模型“可能能看”。错误地内联图像会永久污染线程；而保守地返回一行文本只会让代理改走其他路径，成本完全不是一个量级。

**行动项**: 对所有能力门控的默认值进行审计，确认未知能力一律采用安全保守策略；为 `modelCanSeeImages()` 补充 `true` / `false` / `undefined` 三种状态的单测。

### 3. 数据清洗器必须与 SDK 输出格式同步演进

AI SDK 从 `image-data` / `file-data` 迁移到 `file` 后，`BINARY_CONTENT_BLOCK_TYPES` 未同步更新。清洁器继续“看不见”新二进制形态，就会把 base64 当普通文本改写，造成不可逆线程污染。

**行动项**: 建立中心化、版本化的二进制内容块类型定义；新增输出形态时，强制同步更新 cleaner 保护集合，并增加测试覆盖新旧两种形态。

### 4. 跨平台文件处理上限必须独立于平台优化路径

macOS 专属的 `sips` 在非 Mac 平台静默失效，导致 1600px 降采样完全不可用。字节上限必须是独立不变量，平台优化只能作为附加优化，不能作为唯一防线。

**行动项**: Read 图像路径必须强制 `MAX_IMAGE_BYTES` 不依赖 resize；中长期应实现跨平台图像降采样/限制管线，或在非 macOS 平台提供明确的能力检查。

## 预防措施

### 短期

- [ ] 为 `modelCanSeeImages()` 以及 Read、Screenshot、Browser Screenshot 的 `toModelOutput` 增加回归测试，覆盖 vision 为 true / false / undefined 以及