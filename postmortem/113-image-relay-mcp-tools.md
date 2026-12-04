# Postmortem: 截图与图像在工具/MCP链路中的传递问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-113 |
| **严重级别** | P1 - 高优先级（核心能力失效，严重影响 computer-use / 多模态工具链路） |
| **影响范围** | 所有依赖截图、图像文件读取、MCP 图片返回的用户；尤其是使用 `Screenshot`、`Read <image>`、Playwright/Puppeteer/MCP computer-use、以及需要模型“看见”界面的工作流 |
| **发生时间** | 2026-04-20 12:40 ~ 2026-04-20 13:44 |
| **持续时间** | 约 1 小时 4 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

本次事故是一次典型的**多模态内容在工具结果传递链路中被静默降级或破坏**的问题，影响了 Alma 的截图理解、图像文件读取、MCP 工具图像透传，以及 computer-use 工作流的稳定性。

问题主要表现为三类：

1. **工具返回的图像没有真正送达模型**  
   `Screenshot` 工具与 `Read` 工具本应把图片作为视觉输入传给多模态模型，但由于仍使用 AI SDK v4/v5 的旧字段 `experimental_toToolResultContent`，在 AI SDK v6 中该字段被运行时静默忽略。结果是模型没有“看到”截图，而只是收到文本或包含大段 base64 的 JSON 文本。

2. **MCP 返回的图像/音频内容在客户端被丢弃**  
   `electron/mcp-client.ts` 原实现会把 MCP 工具结果中的 `content` 数组强制过滤为纯文本，只提取 `c.type === 'text'` 的内容。所有图片、音频、resource/blob 等内容被直接丢弃，导致 MCP 服务端即便正确返回截图，模型依然不可见。

3. **修复 MCP 图像透传后，又被结果清洗器截断 base64**  
   MCP 工具通常命名包含 `__`，会进入 `toolResultCleaner` 的 compact mode。该逻辑会截断绝大多数字符串字段，而 MCP 图像块中的 base64 位于 `.data` 字段，未被视为二进制白名单字段，导致 JPEG base64 被截断，Anthropic 等提供方报出 `invalid base64 data`。

此外，在同一天引入 MCP computer-use 对齐能力后，还暴露出一个**用户体验回归**：模型为了启动目标 App 退回使用 `open -b <bundle>`，导致应用被前置激活、抢占焦点，违背“后台驱动目标 App，不打断用户当前工作”的设计目标。随后通过新增 `launch_app` 能力与 `get_app_state` 自动后台启动机制进行修复。

从本质上看，这不是单点 bug，而是一次**跨层协议适配失配**：工具层、MCP 客户端层、工具结果清洗层分别对“多模态内容”的数据结构做了过时、文本化、或不安全的假设，最终导致图像在多条链路中“看似成功、实际失效”。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-20 12:40 | 修复 `Read` 图像读取与 `Screenshot` 工具在 AI SDK v6 下无法把图像真正送达模型的问题 | `50abe430` |
| 2026-04-20 13:18 | 新增 computer-use MCP server；修复 MCP 客户端把图片/音频内容错误降级为纯文本的问题 | `e7720dae` |
| 2026-04-20 13:44 | 修复 MCP 图片 base64 在 toolResultCleaner 中被截断；同时修复 computer-use 启动 App 抢焦点问题 | `8e1a9e7b` |

## 根因分析

### 问题 1: 工具结果接口仍使用 AI SDK 旧版字段，导致图片内容被静默丢弃

**文件**: `electron/tools/screenshot.ts`

**问题**：  
`screenshotTool` 仍使用 AI SDK v4/v5 时代的 `experimental_toToolResultContent`。在 AI SDK v6 中，该字段不再生效，TypeScript 虽然可提示异常，但运行时不会抛错，而是直接忽略。于是截图工具返回的图片并未作为真正的视觉内容发送给模型，模型只能看到文本描述，或者根本无法基于截图进行下一步操作。

这类问题具有很强的隐蔽性：  
- 工具调用本身“成功”  
- UI 上看似有截图、有路径、有返回值  
- 但模型实际未接收到 `image-data` 类型内容块

```typescript
// 问题代码
experimental_toToolResultContent: result => {
    if (result.success && result.image_base64) {
        return [
            {
                type: 'text' as const,
                text: `Screenshot captured (${result.width}x${result.height}, resized to ${MAX_MODEL_WIDTH}px wide for context). Full resolution saved at: ${result.full_image_path}`,
            },
            { type: 'image' as const, data: result.image_base64, mimeType: 'image/jpeg' as const },
        ];
    }
    return [{ type: 'text' as const, text: result.error || 'Screenshot failed' }];
},
```

**修复**：  
改为使用 AI SDK v6 的 `toModelOutput`，并显式输出 `type: 'content'`，其中图片部分使用 `image-data` 与 `mediaType`。这样 provider 能将其识别为真实视觉输入，而不是普通文本字段。

```typescript
// 修复代码
toModelOutput: ({ output }) => {
    if (output.success && output.image_base64) {
        return {
            type: 'content' as const,
            value: [
                {
                    type: 'text' as const,
                    text: `Screenshot captured (${output.width}x${output.height}, resized to ${MAX_MODEL_WIDTH}px wide for context). Full resolution saved at: ${output.full_image_path}`,
                },
                { type: 'image-data' as const, data: output.image_base64, mediaType: 'image/jpeg' as const },
            ],
        };
    }
    return { type: 'text' as const, value: output.error || 'Screenshot failed' };
},
```

---

### 问题 2: `Read` 工具将图片当作普通文件处理，无法为多模态模型提供视觉输入

**文件**: `electron/tools/read.ts`

**问题**：  
`Read` 工具最初只适配文本读取场景：  
- 按 UTF-8 / 字节数 / 行数截断  
- 输出单一 `content: string`

这意味着当用户或模型通过 `Read <path-to-image>` 读取截图、JPG、PNG、HEIC 等图像文件时，系统并不会把它们作为图像内容传给模型，而是按文本/JSON 路径处理。对于 computer-use 场景，这直接导致“先截图落盘，再 Read 图片”的链路无效。

旧实现没有图像分支，也没有多模态输出结构：

```typescript
// 问题代码
const MAX_LINES = 2000;
const MAX_BYTES = 50 * 1024; // 50KB per read

const readOutputSchema = z.object({
    content: z.string(),
});

description: `Read text from a file. Output is truncated to ${MAX_LINES} lines or ${MAX_BYTES / 1024}KB (whichever is hit first). Use offset/limit for large files. When you need the full file, continue with offset until complete.`,
inputSchema: zodSchema(readInputSchema),
outputSchema: zodSchema(readOutputSchema),
execute: async ({ file_path, offset = 1, limit }) => {
    const resolved = resolveWorkspacePath(file_path);
    await assertFileExists(resolved);
    const buffer = await fs.readFile(resolved);
    const totalBytes = buffer.byteLength;
```

**修复**：  
修复包含两个层面：

1. **按扩展名识别图片并分流处理**  
   对 `jpg/jpeg/png/gif/webp/bmp/tiff/heic` 等格式走 `readImage()`。
2. **把图片编码为 AI SDK v6 可识别的多模态输出**  
   在 `toModelOutput` 中输出一段文本摘要 + 一个 `image-data` 块。
3. **控制上下文体积与兼容性**  
   使用 `sips` 对大图按最长边 1600px 缩放，并将 HEIC/TIFF/BMP 等格式统一转为 JPEG，避免 provider 不兼容和上下文膨胀。

```typescript
// 修复代码
const MAX_BYTES = 50 * 1024; // 50KB per read (text only)

// Keep image payloads under ~400KB base64 so tool-result context doesn't blow up.
// sips `-Z N` resamples to fit within N px on the longest side, preserving aspect.
const MAX_IMAGE_LONGEST_SIDE = 1600;

const IMAGE_EXTENSIONS: Record<string, 'image/jpeg' | 'image/png' | 'image/gif' | 'image/webp' | 'image/bmp' | 'image/tiff' | 'image/heic'> = {
    '.jpg': 'image/jpeg',
    '.jpeg': 'image/jpeg',
    '.png': 'image/png',
    '.gif': 'image/gif',
    '.webp': 'image/webp',
    '.bmp': 'image/bmp',
    '.tif': 'image/tiff',
    '.tiff': 'image/tiff',
    '.heic': 'image/heic',
};

const readOutputSchema = z.object({
    content: z.string(),
    // Image-only fields; populated when the target is an image file.
    is_image: z.boolean().optional(),
    image_base64: z.string().optional(),
    mime_type: z.string().optional(),
    width: z.number().optional(),
    height: z.number().optional(),
});

description: `Read a file. Text files: output is truncated to ${MAX_LINES} lines or ${MAX_BYTES / 1024}KB (whichever is hit first). Use offset/limit for large files. Image files (jpg/png/gif/webp/bmp/tiff/heic): returned as visual content for multimodal models — resized to fit ${MAX_IMAGE_LONGEST_SIDE}px on the longest side.`,
inputSchema: zodSchema(readInputSchema),
outputSchema: zodSchema(readOutputSchema),
execute: async ({ file_path, offset = 1, limit }) => {
    const resolved = resolveWorkspacePath(file_path);
    await assertFileExists(resolved);

    // Route by extension first — cheap and avoids loading a 10MB JPEG
    // as UTF-8 before discovering it's binary.
    const ext = path.extname(resolved).toLowerCase();
    const imageMime = IMAGE_EXTENSIONS[ext];
    if (imageMime) {
        return await readImage(resolved, imageMime);
    }

    const buffer = await fs.readFile(resolved);
    const totalBytes = buffer.byteLength;
},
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

---

### 问题 3: MCP 客户端错误地将所有工具结果“文本化”，图片/音频内容被直接丢弃

**文件**: `electron/mcp-client.ts`

**问题**：  
`getMCPToolSet()` 在执行 MCP 工具后，会对返回结果进行扁平化处理：如果存在 `result.content` 数组，只保留 `c.type === 'text'` 的项，然后将其拼接为字符串。  
这等同于把 MCP 从“结构化多模态协议”降级成了“纯文本协议”。

因此，即使上游 MCP 服务端已经正确返回如下内容：
- `text`
- `image`
- `audio`
- `resource`
- `resource_link`

模型侧最终也只能拿到文字，图像与音频全部丢失。这影响了：
- 新增的 `computer-use` MCP server
- 既有的 Playwright / Puppeteer MCP server
- 任何返回 screenshot/image block 的第三方 MCP server

```typescript
// 问题代码
const result = await this.callTool(serverName, mcpTool.name, args);
// MCP tool results are typically { content: [...] }
if (result.content && Array.isArray(result.content)) {
    // Extract text content
    const textContent = result.content
        .filter((c: any) => c.type === 'text')
        .map((c: any) => c.text)
        .join('\n');
    return textContent || JSON.stringify(result);
}
return JSON.stringify(result);
```

**修复**：  
核心修复分为两部分：

1. **`execute()` 保留完整 MCP 返回值**，不再提前文本化。
2. **在 `toModelOutput()` 中做协议映射**，将 MCP content parts 映射为 AI SDK v6 `ToolResultOutput`：
   - `text` → `text`
   - `image` → `image-data`
   - `audio` → `file-data`
   - `resource` / `resource_link` → 文本或文件数据

这样 MCP 的多模态能力被完整保留到了模型层。

```typescript
// 修复代码
execute: async args => {
    try {
        // Preserve the full MCP result — image/audio/resource
        // parts are routed to the model via toModelOutput
        // below. Previously this path flattened content to
        // text, which silently dropped screenshots coming
        // back from MCP servers (e.g. Playwright, our
        // computer-use bridge).
        const result = await this.callTool(serverName, mcpTool.name, args);
        return result;
    } catch (error) {
        return {
            __mcp_error: true,
            message: error instanceof Error ? error.message : String(error),
        };
    }
},
toModelOutput: ({ output }) => {
    if (output && typeof output === 'object' && '__mcp_error' in output) {
        return {
            type: 'error-text' as const,
            value: String((output as any).message || 'MCP tool error'),
        };
    }

    const result = output as { content?: unknown; isError?: boolean };
    const contentArr = Array.isArray(result?.content) ? (result.content as any[]) : [];
    if (contentArr.length === 0) {
        return { type: 'text' as const, value: JSON.stringify(output) };
    }

    const parts: Array<
        | { type: 'text'; text: string }
        | { type: 'image-data'; data: string; mediaType: string }
        | { type: 'file-data'; data: string; mediaType: string; filename?: string }
    > = [];

    for (const c of contentArr) {
        if (!c || typeof c !== 'object') continue;
        switch (c.type) {
            case 'text':
                if (typeof c.text === 'string') parts.push({ type: 'text', text: c.text });
                break;
            case 'image':
                if (typeof c.data === 'string' && typeof c.mimeType === 'string') {
                    parts.push({ type: 'image-data', data: c.data, mediaType: c.mimeType });
                }
                break;
            case 'audio':
                if (typeof c.data === 'string' && typeof c.mimeType === 'string') {
                    parts.push({ type: 'file-data', data: c.data, mediaType: c.mimeType });
                }
                break;
            case 'resource': {
                const res = c.resource as any;
                if (!res) break;
                if (typeof res.text === 'string') {
                    parts.push({ type: 'text', text: res.uri ? `[${res.uri}]\n${res.text}` : res.text });
                } else if (typeof res.blob === 'string' && typeof res.mimeType === 'string') {
                    parts.push({
                        type: 'file-data',
                        data: res.blob,
                        mediaType: res.mimeType,
                        filename: res.uri,
                    });
                } else if (typeof res.uri === 'string') {
                    parts.push({ type: 'text', text: `[resource: ${res.uri}]` });
                }
                break;
            }
            case 'resource_link':
                if (typeof c.uri === 'string') {
                    parts.push({ type: 'text', text: `[resource: ${c.uri}]` });
                }
                break;
            default:
                parts.push({ type: 'text', text: JSON.stringify(c) });
        }
    }

    if (parts.length === 0) {
        return { type: 'text' as const, value: JSON.stringify(output) };
    }
    return { type: 'content' as const, value: parts };
},
```

---

### 问题 4: 工具结果清洗器按“字符串截断”策略处理 MCP base64，导致图片损坏

**文件**: `electron/tools/toolResultCleaner.ts`

**问题**：  
在 `e7720dae` 修复 MCP 图像透传后，多模态内容首次真正进入 AI SDK v6 输出链路，但下游又被 `toolResultCleaner` 破坏。

compact mode 会对工具结果中的长字符串进行裁剪，以控制上下文大小。这对普通日志、HTML、JSON 有效，但对 base64 二进制载荷是致命的。MCP 图片块通常采用如下形态：

- `type: 'image'` / `type: 'image-data'`
- `data: '<base64...>'`

由于 `.data` 不在既有 `BINARY_STRING_KEYS` 白名单中，清洗器会把它截断到 ~900 字符，造成：
- base64 不是 4 字节边界
- 提供方解码失败
- 报错 `invalid base64 data`

虽然本次 diff 未展示问题前后的完整函数体，但 commit message 已明确根因：**基于 key 名字白名单的二进制保护策略不足，无法识别 MCP/AI SDK v6 的内容块类型。**

```typescript
// 问题代码（逻辑模式）
// compact mode 会截断所有长字符串，除非 key 命中 BINARY_STRING_KEYS
if (isCompactModeForTool(toolName)) {
    // ...
    if (typeof value === 'string' && !BINARY_STRING_KEYS.has(key)) {
        return truncate(value, 900);
    }
}
```

**修复**：  
修复策略从“按 key 名字猜测二进制字段”升级为“按内容块 type 判定结构语义”。  
当检测到 MCP / AI SDK v6 的二进制内容块形态时，强制保留 `data` / `blob` 字段，不再截断：

```typescript
// 修复代码（逻辑模式）
// detect MCP/AI-SDK-v6 binary content block shapes by their type
// discriminator (image / audio / image-data / file-data) and preserve
// the data / blob fields untouched through the cleaner, no matter
// the tool's safety profile.
if (
    node &&
    typeof node === 'object' &&
    (
        node.type === 'image' ||
        node.type === 'audio' ||
        node.type === 'image-data' ||
        node.type === 'file-data'
    )
) {
    // preserve data/blob untouched
}
```

> 注：该 commit 摘要已清楚说明修复策略，虽未给出完整 diff 片段，但根因与修复逻辑明确且可追溯。

---

### 问题 5: computer-use 缺少“后台启动应用”的原生能力，导致模型退回使用 `open -b` 抢占前台焦点

**文件**: `computer-use/src/AXBridge.swift`、`computer-use/src/Daemon.swift`、`electron/mcp-servers/computer-use.ts`、`electron/server.ts`、`electron/tools/computerUseManager.ts`、`bin/alma`

**问题**：  
在引入 MCP computer-use 后，工具链开始具备更接近 Codex 的自动化能力，但启动应用这一关键能力此前并未以原生 API 暴露。模型若需要操作一个尚未运行的 App，只能退回使用 shell：

```bash
open -b <bundle>
```

而 `open -b` 默认会激活应用，导致：
- 当前前台应用被切走
- 用户焦点被打断
- 切换 Space / 工作区
- 与 Codex 的“后台驱动，不干扰用户”行为不一致

**问题代码**：  
在修复前，没有后台启动入口，也没有 `get_app_state` 的自动后台启动逻辑，模型只能借助外部命令曲线实现。对应能力缺失可从新增代码反推：

```typescript
// 问题代码
// 修复前不存在 launch_app API / MCP tool / CLI subcommand
// get_app_state 也不存在 auto_launch 参数
```

**修复**：  
修复从系统能力层面补齐：

1. **Swift 原生层新增 `launchApp(bundle:activates:)`**
2. **Daemon 暴露 `launch_app` 命令**
3. **HTTP API、CLI、MCP 工具同时暴露 `launch_app`**
4. **`get_app_state` 在 bundle 指定且未运行时自动后台启动**
5. **等待窗口和 AX 树就绪，避免应用启动后过早截图**

Swift 侧核心修复：

```swift
// 修复代码
static func launchApp(bundle: String, activates: Bool = false) async throws -> NSRunningApplication {
    if let existing = NSRunningApplication.runningApplications(withBundleIdentifier: bundle).first {
        return existing
    }
    guard let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: bundle) else {
        throw CUError.appNotFound(bundle)
    }
    let config = NSWorkspace.OpenConfiguration()
    config.activates = activates
    config.addsToRecentItems = false
    config.hides = false
    return try await NSWorkspace.shared.openApplication(at: url, configuration: config)
}
```

Daemon 侧自动后台启动与等待就绪：

```swift
// 修复代码
let autoLaunch = req.args.bool("auto_launch") ?? true

if autoLaunch, let b = bundle, pid == nil,
   NSRunningApplication.runningApplications(withBundleIdentifier: b).isEmpty,
   NSWorkspace.shared.runningApplications.first(where: { $0.localizedName == b }) == nil
{
    if let launched = try? runAsync({ try await AXBridge.launchApp(bundle: b, activates: false) }) {
        let deadline = Date().addingTimeInterval(8.0)
        while Date() < deadline {
            if let wins = try? AXBridge.windows(of: launched), !wins.isEmpty {
                break
            }
            if WindowList.topWindow(for: launched.processIdentifier) != nil {
                break
            }
            Thread.sleep(forTimeInterval: 0.15)
        }
    }
}
```

CLI/API 暴露：

```typescript
// 修复代码
if (subcmd === 'launch_app' || subcmd === 'launch') {
    const bundle = args[2];
    if (!bundle) { console.error('Usage: alma cu launch_app <bundle> [--activates]'); process.exit(1); }
    const body = { bundle, activates: hasFlag('activates') };
    const data = await api('POST', '/api/computer-use/launch_app', body);
    console.log(`${data.app.name || bundle} pid=${data.app.pid}${data.activates ? ' (foreground)' : ' (background)'}`);
    return;
}
```

```typescript
// 修复代码
this.app.post('/api/computer-use/launch_app', (req, res) =>
    cuSend(res, () => computerUseManager.launchApp(req.body?.bundle, req.body?.activates === true))
);
```

MCP tool 暴露：

```typescript
// 修复代码
server.registerTool(
    'launch_app',
    {
        description:
            'Launch an app by bundle id WITHOUT bringing it to the foreground. ' +
            "The user's frontmost app stays put; the launched app opens in the background so Alma can drive it. " +
            'If the app is already running, this is a no-op. ' +
            '`get_app_state` auto-launches too, so you usually do not need to call this explicitly.',
        inputSchema: {
            bundle: z.string().describe('Bundle id, e.g. com.netease.163music.'),
            activates: z.boolean().optional().describe('Force foreground activation. Default false.'),
        },
    },
    async (args, _extra) => {
        const res = await daemon.call('launch_app', { bundle: args.bundle, activates: args.activates ?? false });
        return { content: [textBlock(JSON.stringify(res, null, 2))] };
    }
);
```

---

### 问题 6: 缺少跨层协议一致性约束，导致同一“图像内容”在不同层被用不同结构表示

**文件**: `electron/tools/screenshot.ts`、`electron/tools/read.ts`、`electron/mcp-client.ts`、`electron/tools/toolResultCleaner.ts`

**问题**：  
本次事故暴露出系统内部没有建立统一的“多模态工具结果协议约定”。同一类内容在不同层使用了不同的字段和结构：

- 旧工具层：`experimental_toToolResultContent`
- AI SDK v6：`toModelOutput`
- MCP 层：`content[]` 中的 `image` / `audio` / `resource`
- provider 层：`image-data` / `file-data`
- 清洗层：按 key 白名单截断字符串

由于这些层之间没有统一契约，也缺少端到端测试，导致每一层都“局部正确”，但组合后整体失效。  
这是本次事故最深层的系统性根因。

```typescript
// 问题代码（模式）
// 工具层、MCP层、清洗层对“图片”结构各自假设，缺少统一协议抽象
experimental_toToolResultContent
result.content.filter((c: any) => c.type === 'text')
BINARY_STRING_KEYS.has(key)
```

**修复**：  
本次修复并未完全重构所有协议层，但已向统一方向迈进：

- 工具层统一改用 `toModelOutput`
- MCP 客户端显式将 MCP content 映射为 AI SDK v6 content
- 清洗层开始按内容块 `type` 理解二进制语义，而非仅按 key 名
- computer-use MCP server 直接内联返回截图，减少“截图落盘 → Read 再读取”的中转路径

```typescript
// 修复代码（模式）
toModelOutput: ({ output }) => ({ type: 'content', value: [...] })
case 'image': parts.push({ type: 'image-data', data: c.data, mediaType: c.mimeType })
if (node.type === 'image' || node.type === 'image-data' || node.type === 'file-data') {
    // preserve binary payload
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `50abe430` | fix(tools): Read handles images, Screenshot actually delivers to model (AI SDK v6) |
| `e7720dae` | feat(computer-use): MCP server w/ post-action screenshots + fix MCP image relay |
| `8e1a9e7b` | fix(computer-use): launch apps in background + preserve MCP image base64 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **截图不可见** | 严重 | `Screenshot` 工具虽然执行成功，但模型并未真正接收到截图视觉输入 |
| **图像文件读取失效** | 高 | `Read <image>` 无法作为视觉内容输入模型，computer-use 通过落盘截图再读取的链路不可用 |
| **MCP 图像返回失效** | 严重 | Playwright、Puppeteer、computer-use 等 MCP server 返回的图片被客户端丢弃，模型无法“看见”页面/窗口 |
| **MCP 二进制内容损坏** | 高 | 图像/音频 base64 在 toolResultCleaner 中被截断，导致 provider 侧报 `invalid base64 data` |
| **computer-use 操作回路变长** | 中 | 模型需要额外重新抓取状态或退回文本推理，降低任务成功率与稳定性 |
| **前台焦点被打断** | 中 | 启动目标 App 时可能抢占用户当前前台应用，影响交互体验 |
| **跨格式图像兼容性不足** | 中 | HEIC/TIFF/BMP 等非 web-safe 格式在修复前无法稳定送入模型 |

## 经验教训

### 1. 协议升级不能只依赖类型检查，必须有运行时与端到端验证

本次首个根因是 AI SDK 已升级到 v6，但工具层仍在使用旧字段名。TypeScript 已提示不匹配，但运行时选择了“静默忽略”，从而形成“编译时可见、运行时无声失败”的高风险模式。

对于这类协议升级，不能只依赖：
- IDE/TS 报错
- 单层单元测试
- 肉眼检查工具返回值

必须验证**模型最终是否收到正确模态内容**。

**行动项**: 为所有返回图像/音频的工具增加 provider 级端到端测试，验证实际请求中存在 `image-data` / `file-data` 块。

### 2. 多模态内容不能在中间层被“文本化”处理

MCP 客户端的问题表明，一旦在中间适配层把结构化结果简化为字符串，就会不可逆地丢失图像、音频、资源引用等信息。  
中间层应尽可能保留完整语义，延迟到最末端才做协议映射。

**行动项**: 制定统一规范：适配层默认“保留结构化内容”，禁止无条件 `JSON.stringify` / 纯文本提取，除非明确进入 fallback 分支。

### 3. 二进制数据保护不能依赖字段名白名单

`toolResultCleaner` 的问题说明，“根据 key 是否叫 `image_base64` 来判断是否二进制”非常脆弱。一旦协议更换字段名（如 MCP 的 `data`），就会发生破坏性截断。

正确做法应当是：
- 依据结构语义（`type: image-data/file-data`）
- 依据 MIME
- 依据上层 schema
- 在必要时使用专门的二进制包装对象

**行动项**: 重构 tool result cleaning 逻辑，使其优先按内容类型和 schema 判断，而非按字符串 key 名。

### 4. 能力缺失会诱导模型走错误路径

computer-use 没有原生后台启动能力时，模型自然会选择 shell 命令 `open -b` 作为替代方案。这不是模型“做错了”，而是系统没有暴露正确能力，迫使其走了副作用更大的路径。

**行动项**: 对技能文档中的“高频替代路径”进行审计，识别哪些 shell fallback 实际上应提升为一等工具能力。

## 预防措施

### 短期
- [ ] 为 `Screenshot`、`Read(image)`、MCP image/audio 返回添加集成测试，验证 `toModelOutput` 最终内容结构
- [ ] 增加 MCP 工具回放测试，覆盖 `text` / `image` / `audio` / `resource` / `resource_link` 全类型
- [ ] 为 `toolResultCleaner` 添加 base64 完整性测试，确保不会截断 `image-data` / `file-data`
- [ ] 对 AI SDK 升级路径建立检查清单，扫描旧字段如 `experimental_toToolResultContent`
- [ ] 对 computer-use 增加前台焦点回归测试，确保后台启动不抢焦点

### 长期
- [ ] 建立统一的“工具结果多模态协议”抽象层，避免工具层、MCP 层、清洗层分别定义各自的数据结构
- [ ] 将 tool result cleaning 改为 schema-aware / content-type-aware，而不是基于字段名截断
- [ ] 建立 provider 级 E2E 套件，验证模型真实收到的内容块，而非仅验证本地对象结构
- [ ] 为 MCP 引入标准化适配库，统一把 MCP content 映射到 AI SDK 输出，避免每处手写转换逻辑
- [ ] 审计所有 shell fallback 路径，优先把高价值、低副作用能力提升为原生工具或 MCP 工具

## 相关文档

- `electron/tools/read.ts` - `Read` 工具图像识别、缩放、重编码与 `toModelOutput` 实现
- `electron/tools/screenshot.ts` - 截图工具从旧版 `experimental_toToolResultContent` 迁移到 AI SDK v6 `toModelOutput`
- `electron/mcp-client.ts` - MCP 工具结果保留完整结构并映射为 AI SDK v6 多模态输出
- `electron/tools/toolResultCleaner.ts` - 工具结果清洗逻辑，修复 MCP/AI-SDK-v6 二进制内容被截断问题
- `electron/mcp-servers/computer-use.ts` - computer-use MCP server，返回操作后截图并新增 `launch_app`
- `electron/mcp-servers/computer-use-register.ts` - computer-use MCP server 自动注册逻辑
- `electron/server.ts` - 暴露 `launch_app` 等 computer-use API
- `electron/tools/computerUseManager.ts` - computer-use 管理器，承接服务端启动与状态获取能力
- `computer-use/src/AXBridge.swift` - 原生 App 后台启动实现
- `computer-use/src/Daemon.swift` - daemon 命令分发、自动后台启动、等待窗口就绪
- `bin/alma` - CLI 新增 `alma cu launch_app`
- `electron/skills/bundled/computer-use/SKILL.md` - computer-use 使用文档，明确禁止 `open -b`，说明后台启动与 MCP 优先路径
- `scripts/build-computer-use-mcp.ts` - computer-use MCP 构建脚本
- `package.json` - 增加 `build:computer-use-mcp` 构建入口
- `.gitignore` - 忽略 `bin/alma-computer-use-mcp.mjs` 构建产物
- `.eslintrc.cjs` - MCP SDK 固定签名下的 unused args lint 配置调整