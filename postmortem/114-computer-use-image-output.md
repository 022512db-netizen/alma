# Postmortem: computer-use 图像结果传递与结构保真问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-114 |
| **严重级别** | P1 - 高严重（核心功能异常，影响多轮对话与视觉工具可用性） |
| **影响范围** | 所有使用 `computer-use` MCP 工具、以及历史上包含 Read/Screenshot 图像输出记录的用户；影响图像渲染、工具结果回放、后续轮次模型输入与部分工具参数校验 |
| **发生时间** | 2026-04-24 01:19 ~ 2026-04-24 03:34 |
| **持续时间** | 约 2 小时 15 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

本次事故集中暴露了 `computer-use` 图像类工具链路中的三个耦合问题：**图像结果结构在存储阶段被破坏、渲染层未识别 MCP 图像返回格式、以及工具输入对 LLM 常见“0/null 哨兵值”缺乏容错**。这些问题叠加后，导致用户在使用 `computer-use`、`Read`、`Screenshot` 等能力时，虽然工具调用表面上完成，但实际出现以下异常：

1. **图片不显示，退化为原始 JSON 文本**：MCP 返回的图像内容未被前端识别，用户看到的是 JSON dump 而不是截图。
2. **历史记录回放后续轮次失败**：旧数据中的图像输出在入库时被截断并字符串化，`toModelOutput` 回放时生成 `{ value: undefined }`，触发 `AI_InvalidPromptError`。
3. **模型“看到”的不是图像而是损坏文本**：数据库中被截断的 base64 中间串进入后续轮次，视觉上下文丢失，模型无法正确理解屏幕状态。
4. **工具参数误报校验错误**：LLM 常以 `0` 或 `null` 表示“未提供”的可选数值参数，而 `.positive()` / `.min(1)` 等 schema 会将其判为 `too_small`，造成调用在 UI 上看似成功、实则返回错误文本给模型。

这是一起**结构保真失败**导致的复合型事故。问题不只是“图片没显示”，而是从**工具输出 → 数据库存储 → UI 渲染 → 历史回放 → 下一轮模型输入**整条链路中，系统没有始终保证结构化图像结果的可恢复性与兼容性，最终影响了用户的核心 computer-use 使用体验与对话连续性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-24 01:19 | 修复服务端存储截断逻辑，保留内建图像工具结构 | `64919c8b` |
| 2026-04-24 02:25 | 为 Read/Screenshot 的 `toModelOutput` 增加兼容旧字符串化输出的防御逻辑 | `8f4b8a86` |
| 2026-04-24 03:34 | 修复 computer-use MCP 图像渲染、存储豁免与可选数字参数 `too_small` 误报问题 | `bb723e41` |

## 根因分析

### 核心问题：系统对“图像结果是结构化数据而非普通文本”的假设不一致

此次事故的根本原因不是单点代码错误，而是多个模块对工具输出的理解不一致：

- **存储层**把大对象统一 `JSON.stringify` 后截断，破坏了 discriminated union 的结构；
- **渲染层**只识别内建工具的扁平图像结构，不识别 MCP 的 `content[]` 图像块；
- **模型输出适配层**默认历史 output 一定是对象，未兼容旧数据已被字符串化的情况；
- **输入校验层**对 LLM 生成参数过于“理想化”，假设可选正整数会被省略，而实际模型经常传 `0`。

换言之，系统缺少一个跨层一致的原则：**图像类工具输出必须在存储、回放、渲染和模型重放过程中保持结构稳定与可识别性**。

---

### 问题 1: 数据库存储截断破坏图像输出结构

**文件**: `electron/server.ts`

**问题**：  
服务端的 `truncateFieldForStorage` 会对超过阈值的对象执行 `JSON.stringify` 并截断。这对于普通大文本是合理的，但对于图像工具输出（如 `Read` / `Screenshot` 的 `{ is_image, image_base64, mime_type, ... }`）会把结构化对象压扁成一段被截断的字符串。  
一旦结构被破坏：

- 前端无法再通过 `is_image` / `image_base64` 识别其为图片；
- 后续回放时模型拿到的是截断的 JSON/base64 文本；
- 图像不再是“可渲染、可理解、可重放”的结构化结果。

```typescript
// 问题代码
if (typeof value === 'object' && value !== null) {
    // Handle Bash tool output: { stdout, stderr, ... }
    let objModified = false;
    const result = { ...value };
```

**修复**：  
在服务端存储截断逻辑中，为内建图像输出增加早返回：如果对象满足 `is_image === true` 且 `image_base64` 为字符串，则直接保留原结构，不做 stringify-truncate。

```typescript
// 修复代码
if (typeof value === 'object' && value !== null) {
    // Image outputs are already size-bounded by readImage()'s resize step.
    // Stringify-truncating would destroy is_image/image_base64 and prevent
    // the renderer (tool.tsx imagePayload detection) from showing the image.
    if (value.is_image === true && typeof value.image_base64 === 'string') {
        return value;
    }
    // Handle Bash tool output: { stdout, stderr, ... }
    let objModified = false;
    const result = { ...value };
```

---

### 问题 2: 旧数据库记录回放时，`toModelOutput` 可能返回非法 `undefined`

**文件**: `electron/tools/read.ts`, `electron/tools/screenshot.ts`

**问题**：  
在第一阶段修复之前，数据库中已经存在被字符串化/截断的历史图像输出。`Read` 和 `Screenshot` 的 `toModelOutput` 默认假设 `output` 是结构化对象，并直接访问 `output.content`、`output.image_base64` 等字段。  
当 `output` 实际是字符串或 `null` 时，逻辑会退化为返回文本结果，但 `value` 可能是 `undefined`，这不符合 AI SDK 对 `ModelMessage` 的 schema 要求，最终导致后续轮次抛出 `AI_InvalidPromptError`。

#### 2.1 Read 工具的回放兼容性问题

**文件**: `electron/tools/read.ts`

```typescript
// 问题代码
toModelOutput: ({ output }) => {
    if (output.is_image && output.image_base64 && output.mime_type) {
        return {
            type: 'content' as const,
            value: [
                { type: 'text' as const, text: output.content },
                { type: 'image-data' as const, data: output.image_base64, mediaType: output.mime_type },
            ],
        };
    }
    return { type: 'text' as const, value: output.content };
},
```

**修复**：  
增加防御性判断：如果 `output` 不是对象，则始终返回合法字符串；即使对象字段缺失，也用空字符串兜底，避免 `value: undefined`。

```typescript
// 修复代码
toModelOutput: ({ output }) => {
    // Older DB records may have stored this output as a truncated JSON
    // string instead of an object. Never return value:undefined — AI SDK's
    // ModelMessage schema requires value to be a string and will throw
    // AI_InvalidPromptError on subsequent turns.
    if (typeof output !== 'object' || output === null) {
        return { type: 'text' as const, value: typeof output === 'string' ? output : String(output ?? '') };
    }
    if (output.is_image && output.image_base64 && output.mime_type) {
        return {
            type: 'content' as const,
            value: [
                { type: 'text' as const, text: output.content ?? '' },
                { type: 'image-data' as const, data: output.image_base64, mediaType: output.mime_type },
            ],
        };
    }
    return { type: 'text' as const, value: output.content ?? '' };
},
```

#### 2.2 Screenshot 工具的回放兼容性问题

**文件**: `electron/tools/screenshot.ts`

```typescript
// 问题代码
toModelOutput: ({ output }) => {
    if (output.success && output.image_base64) {
        return {
            type: 'content' as const,
```

**修复**：  
同样加入对字符串化旧记录的防御逻辑，保证任何情况下都返回合法文本值，而不是让回放链路抛出 schema 错误。

```typescript
// 修复代码
toModelOutput: ({ output }) => {
    // Older DB records may have stored this output as a truncated JSON
    // string instead of an object. Never return value:undefined — AI SDK's
    // ModelMessage schema requires value to be a string.
    if (typeof output !== 'object' || output === null) {
        return { type: 'text' as const, value: typeof output === 'string' ? output : String(output ?? '') };
    }
    if (output.success && output.image_base64) {
        return {
            type: 'content' as const,
```

---

### 问题 3: 前端渲染器只识别内建图像结构，不识别 MCP `content[]` 图像块

**文件**: `src/components/ai-elements/tool.tsx`

**问题**：  
前端的图像检测逻辑只支持内建 `Read/Screenshot` 的扁平结构，例如：

```typescript
{ image_base64, mime_type }
```

但 `computer-use` MCP 返回的是另一种合法结构：

```typescript
{ content: [{ type: 'image', data, mimeType }, ...] }
```

由于渲染器没有 MCP 分支，这些结果会落入通用 JSON 渲染路径，导致用户看到的是原始结构文本而不是图片。  
这不是“后端没返回图”，而是**前端对异构工具返回协议支持不完整**。

**问题代码**：  
本次 diff 未完整展示 `tool.tsx` 的旧实现，但 commit message 明确指出旧逻辑“only matched built-in Read/Screenshot's flat `{image_base64, mime_type}`”，即图像探测仅匹配扁平结构，导致 MCP 图像结果 fall through 到原始 JSON 展示。

**修复**：  
在 `tool.tsx` 中新增对 MCP `content[]` 图像块结构的识别，支持：

- 从 `content` 数组中提取多个 `image` 块；
- 拼接 `text` 块作为图像说明文字；
- 正确渲染 computer-use 返回的截图。

虽然 diff 未提供完整代码片段，但从提交说明可确认修复思路为：**在现有 imagePayload detector 中增加 MCP-shape branch，并支持 multiple images + caption text concat**。

---

### 问题 4: `computer-use` MCP 工具输出在消息级截断中仍会被破坏

**文件**: `electron/server.ts`

**问题**：  
即使单字段截断对某些对象做了保护，消息级的 `truncateMessageForStorage` 仍会对所有 `tool-*` part 默认处理。对于 `tool-computer-use__*` 这类 MCP 工具，返回结果可能包含：

- 下采样后的截图；
- AX tree；
- 图像与文本混合的 `content[]`。

若仍按普通大对象统一截断，会把整个 `output` 结构折叠成字符串，继续破坏 renderer 和模型回放所依赖的 discriminated union。

```typescript
// 问题代码
const parts = message.parts.map((part: any) => {
    const ptype = part.type || '';
    if (!ptype.startsWith('tool-')) return part;

    // Check 'output' field
    if (part.output !== undefined) {
```

**修复**：  
引入 `STORAGE_TRUNCATE_EXEMPT_TOOL_PREFIXES`，对 `tool-computer-use__` 前缀的工具结果整体豁免截断；同时在字段级截断中增加对 MCP 图像内容数组的特殊保护。

```typescript
// 修复代码
// Tool-id prefixes that should never have their outputs truncated for storage.
// computer-use MCP tools return post-action screenshots (base64 JPEGs, often
// 100-500KB each) that are already downsampled on the MCP server side —
// truncating them collapses the discriminated-union content[] into a string,
// breaking both the renderer and the next turn's model view of the screen.
const STORAGE_TRUNCATE_EXEMPT_TOOL_PREFIXES = ['tool-computer-use__'];

const truncateMessageForStorage = (message: UIMessage): UIMessage => {
    if (message.role !== 'assistant' || !message.parts) return message;

    const parts = message.parts.map((part: any) => {
        const ptype = part.type || '';
        if (!ptype.startsWith('tool-')) return part;
        if (STORAGE_TRUNCATE_EXEMPT_TOOL_PREFIXES.some(p => ptype.startsWith(p))) return part;

        // Check 'output' field
        if (part.output !== undefined) {
```

以及：

```typescript
// 修复代码
if (typeof value === 'object' && value !== null) {
    // Image outputs are already size-bounded by readImage()'s resize step.
    // Stringify-truncating would destroy is_image/image_base64 and prevent
    // the renderer (tool.tsx imagePayload detection) from showing the image.
    if (value.is_image === true && typeof value.image_base64 === 'string') {
        return value;
    }
    // MCP image content: { content: [{type:'image', data, mimeType}, ...] }.
    // Same reason — stringify-truncation collapses the discriminated union
    // so the renderer can't find the image block, and the model on the
```

> 注：diff 截断于注释中段，但从 commit message 可以明确确认这里增加了对 MCP 图像 `content[]` 结构的 early-return 保护。

---

### 问题 5: Zod 对可选数字参数的严格下界校验与 LLM 实际输出模式不兼容

**文件**: `electron/mcp-servers/computer-use.ts`

**问题**：  
多个 `computer-use` 工具把可选数字参数定义为 `.positive()` 或 `.min(1)`，例如：

- `days`
- `pid`
- `screenshot_max_width`
- `click_count`
- `pages`

这在人类手写调用时通常没问题，但 LLM 在“没有值”时常输出 `0` 或 `null`，而不是省略字段。结果是这些调用在进入 handler 之前就被 Zod 判定为 `too_small`。  
更严重的是，SDK 会把这类验证错误包装成 `isError: true` 的文本内容返回，UI 上可能看起来“工具调用有返回”，但模型实际收到的是错误负载，形成隐性失败。

#### 5.1 以 `list_apps` 为例：可选参数 `days` 误报 too_small

```typescript
// 问题代码
inputSchema: {
    days: z.number().int().positive().max(90).optional().describe('Lookback window for recency (days). Default 14.'),
},
...
const res = (await daemon.call('list_apps', { days: args.days ?? 14 })) as { apps: unknown[] };
```

**修复**：  
去掉 schema 下界限制，在 handler 边界使用 `posIntOr()` 做归一化，把非正数回退为默认值。

```typescript
// 修复代码
const posIntOr = <T extends number | undefined>(v: unknown, defaultVal: T): number | T => {
    return typeof v === 'number' && Number.isFinite(v) && v > 0 ? Math.floor(v) : defaultVal;
};

inputSchema: {
    days: z.number().int().max(90).optional().describe('Lookback window for recency (days). Default 14.'),
},
...
const res = (await daemon.call('list_apps', { days: posIntOr(args.days, 14) })) as { apps: unknown[] };
```

#### 5.2 目标对象中的 `pid/window_id/bundle` 缺乏统一归一化

```typescript
// 问题代码
type TargetRef = { bundle?: string; pid?: number; window_id?: number };
```

旧逻辑在各工具中零散传递 `args.pid`、`args.window_id`、`args.bundle`，未统一处理 `0`、空字符串等无效值。

**修复**：  
新增 `normalizeTarget()`，在所有相关工具调用前统一清洗目标引用。

```typescript
// 修复代码
type TargetRef = { bundle?: string; pid?: number; window_id?: number };

/**
 * Coerce the target-ref fields a caller supplied into something the daemon
 * will accept. Trims `pid: 0` and `window_id: 0` (common LLM
 * "I have no value" sentinels) back to `undefined`, and drops empty strings.
 */
function normalizeTarget(args: { bundle?: string; pid?: number; window_id?: number }): TargetRef {
    return {
        bundle: typeof args.bundle === 'string' && args.bundle.length > 0 ? args.bundle : undefined,
        pid: typeof args.pid === 'number' && args.pid > 0 ? Math.floor(args.pid) : undefined,
        window_id: typeof args.window_id === 'number' && args.window_id > 0 ? Math.floor(args.window_id) : undefined,
    };
}
```

#### 5.3 以 `click` 为例：参数校验与实际执行脱节

```typescript
// 问题代码
click_count: z.number().int().min(1).max(3).optional().describe('1=single, 2=double, 3=triple. Default 1.'),
...
const payload: Record<string, unknown> = {
    button: args.button ?? 'left',
    click_count: args.click_count ?? 1,
    strategy: args.strategy ?? 'auto',
    show_cursor: true,
};
...
if (args.pid !== undefined) payload.pid = args.pid;
...
return respond(`click ok (${args.ref ?? `${args.x},${args.y}`})`, { bundle: args.bundle, pid: args.pid, window_id: args.window_id });
```

**修复**：  
使用 `normalizeTarget()` 和 `posIntOr()`，把 `0` 等哨兵值在 handler 层转为默认值或 `undefined`。

```typescript
// 修复代码
click_count: z.number().int().max(3).optional().describe('1=single, 2=double, 3=triple. Default 1.'),
...
const target = normalizeTarget(args);
const payload: Record<string, unknown> = {
    button: args.button ?? 'left',
    click_count: posIntOr(args.click_count, 1),
    strategy: args.strategy ?? 'auto',
    show_cursor: true,
};
...
if (target.pid !== undefined) payload.pid = target.pid;
...
return respond(`click ok (${args.ref ?? `${args.x},${args.y}`})`, target);
```

#### 5.4 多个工具存在同类问题

同一问题还出现在：

- `get_app_state`
- `perform_secondary_action`
- `drag`
- `type_text`
- `press_key`
- `scroll`
- `set_value`

例如 `scroll`：

```typescript
// 问题代码
pages: z.number().int().positive().max(20).optional(),
...
await daemon.call('scroll', {
    ref: args.ref,
    direction: args.direction,
    pages: args.pages ?? 1,
    show_cursor: true,
});
return respond(`scrolled ${args.direction} ×${args.pages ?? 1}`, { bundle: args.bundle, pid: args.pid, window_id: args.window_id });
```

```typescript
// 修复代码
pages: z.number().int().max(20).optional(),
...
const target = normalizeTarget(args);
await daemon.call('scroll', {
    ref: args.ref,
    direction: args.direction,
    pages: posIntOr(args.pages, 1),
    show_cursor: true,
});
return respond(`scrolled ${args.direction} ×${posIntOr(args.pages, 1)}`, target);
```

---

## 修复方案

### 1. 保证图像输出在存储层“结构不坍塌”

对于图像类结果，不能把结构化对象视作普通大文本处理。修复采用两层保护：

- 在 `truncateFieldForStorage()` 中对内建图像对象和 MCP 图像 `content[]` 结构做 early-return；
- 在 `truncateMessageForStorage()` 中对 `tool-computer-use__*` 整体豁免截断。

这确保了：

- renderer 能继续识别图像；
- 模型回放能拿到完整结构；
- 历史线程加载不会把视觉内容退化成字符串。

### 2. 对历史脏数据做防御性兼容

数据库中已经存在旧版本写入的损坏记录，因此仅修复存储逻辑还不够。`Read` / `Screenshot` 的 `toModelOutput()` 必须对：

- `string`
- `null`
- 字段缺失对象

都进行稳健兜底，保证永远输出合法 schema。

### 3. 渲染层支持多种图像协议形状

前端不应假设“图像输出只有一种结构”。`tool.tsx` 修复后支持：

- 扁平 `image_base64` / `mime_type`
- MCP `content[]` 中的多个 `image` 块
- 文本块合并为 caption

这是从“工具特例识别”向“协议形状识别”迈进的一步。

### 4. 在 handler 边界做 LLM 友好的参数归一化

LLM 生成参数时常用 `0`、`null`、空字符串作为“无值”哨兵。与其在 schema 层严格拒绝，不如在 handler 边界统一归一化：

- `posIntOr()`：非正整数回退默认值
- `normalizeTarget()`：清洗 `pid/window_id/bundle`

这能显著降低“调用形式看似成功，实际返回错误负载”的隐性失败。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `64919c8b` | fix(server): preserve image tool output structure in DB truncation |
| `8f4b8a86` | fix(tools): defensive toModelOutput for Read/Screenshot against stringified outputs |
| `bb723e41` | fix(computer-use-mcp): render returned images + stop spurious too_small + preserve structure |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **图像无法渲染** | 高 | `computer-use` 返回的截图在 UI 中显示为原始 JSON，而不是可见图像 |
| **视觉上下文丢失** | 高 | 后续轮次模型读取到被截断/字符串化的图像结果，无法正确理解屏幕状态 |
| **历史记录回放失败** | 高 | 旧记录在 `toModelOutput` 时可能生成非法 `value`，触发 `AI_InvalidPromptError` |
| **工具调用隐性失败** | 中 | 可选数字参数传入 `0`/`null` 时触发 `too_small`，UI 有返回但模型拿到的是错误文本 |
| **多轮对话质量下降** | 中 | 用户需要重复截图、重复说明当前界面，降低 computer-use 任务连续性 |
| **调试复杂度上升** | 中 | 错误分布于渲染、存储、回放、校验四个层次，问题表象不一致，增加排查成本 |

## 经验教训

### 1. 结构化工具输出不能按“大文本”统一处理

图像输出本质上是带判别字段的结构化协议，不是普通字符串。只要在任一层将其 `stringify + truncate`，就会同时破坏：

- UI 渲染识别
- 历史记录回放
- 模型下一轮输入
- 调试可读性

**行动项**: 为所有工具输出定义“可截断/不可截断”分类规则，并在存储层统一执行白名单与结构保真检查。

### 2. 渲染器必须面向协议形状，而不是面向单一工具实现

前端图像渲染曾隐含假设“只有 Read/Screenshot 会返回图像”，这导致 MCP 引入后协议扩展无法被识别。渲染层应依赖统一的数据形状，而不是写死某个工具的返回格式。

**行动项**: 建立工具输出 schema 注册机制，为图像、文本、content[] 等形状提供统一渲染适配层。

### 3. 对 LLM 输入参数要做“宽进严出”，不要假设模型会严格遵循理想 schema

LLM 与人类/程序调用方不同，常使用 `0`、`null`、空字符串作为缺省值。若在 schema 层直接拒绝，会把大量可恢复输入转化为工具错误。  
对于可默认化的字段，更适合在 handler 边界归一化，而不是在 schema 层过早失败。

**行动项**: 为 MCP/工具层新增“LLM-compatible schema design guideline”，明确哪些字段应在 handler 归一化，哪些字段必须严格校验。

### 4. 修复写路径时，必须同步考虑历史脏数据的读路径兼容

`64919c8b` 修复了新写入数据，但历史数据库记录仍然可能是坏的。若没有 `8f4b8a86` 的兼容修复，旧线程依然会在重放时失败。  
任何涉及存储格式的 bug，都必须同时设计：

- 新数据不再写坏
- 旧数据如何容忍
- 是否需要迁移脚本

**行动项**: 建立“存储格式修复 checklist”，要求所有涉及 DB 表示层变更的修复同时评估历史数据兼容策略。

## 预防措施

### 短期
- [ ] 为 `Read`、`Screenshot`、`computer-use` 增加端到端测试，覆盖“生成图像 → 入库 → 重新加载线程 → 下一轮继续对话”链路
- [ ] 为 `tool.tsx` 增加图像协议形状测试，覆盖扁平结构与 MCP `content[]` 结构
- [ ] 为 `truncateFieldForStorage()` 与 `truncateMessageForStorage()` 增加回归测试，验证图像类结果不会被结构性破坏
- [ ] 为 `computer-use` 工具增加 `0/null/''` 参数兼容测试，覆盖 `pid`、`days`、`click_count`、`pages`、`screenshot_max_width`

### 长期
- [ ] 建立统一的工具输出 schema 层，明确图像、文本、复合 content 的标准表示，减少各工具自定义形状
- [ ] 对数据库中的历史字符串化图像记录进行扫描与评估，必要时提供迁移或修复脚本
- [ ] 将“结构保真”纳入存储层设计原则，对 discriminated union 结果默认禁止 stringify-truncate
- [ ] 建立 LLM 工具接口设计规范，要求 optional numeric fields 使用 handler-normalization 模式，而非简单依赖 `.positive()` / `.min(1)`

## 相关文档

- `electron/server.ts` - 服务端工具输出截断与消息入库存储逻辑
- `electron/tools/read.ts` - Read 工具的 `toModelOutput` 适配与历史数据兼容
- `electron/tools/screenshot.ts` - Screenshot 工具的 `toModelOutput` 适配与历史数据兼容
- `electron/mcp-servers/computer-use.ts` - computer-use MCP 工具定义、参数校验与目标归一化逻辑
- `src/components/ai-elements/tool.tsx` - 工具结果渲染与图像 payload 识别逻辑