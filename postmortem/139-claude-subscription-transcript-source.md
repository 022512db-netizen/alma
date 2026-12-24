# Postmortem: Claude 订阅文本来源切换与模型适配问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-139 |
| **严重级别** | P1 - 高优先级（核心对话功能异常，影响 Claude 订阅能力可用性与输出正确性） |
| **影响范围** | 所有使用 `claude-subscription` 提供方的用户；主要影响 `/api/chat/completions` 路径下的流式/非流式回复、长上下文对话、多轮历史、系统提示词、附件场景 |
| **发生时间** | 2026-06-03 03:15 ~ 2026-06-03 14:56 |
| **持续时间** | 约 11 小时 41 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

本次事故集中暴露了 `claude-subscription` 提供方在 **AI SDK 升级适配** 与 **交互式 Claude CLI 输出来源设计** 两个层面的问题。

首先，在 `ai` v6 环境下，平台驱动的是 `LanguageModelV3` 接口，但 `electron/claude-cli-model.ts` 中的 `claude-subscription` 模型仍声明为 `specificationVersion: 'v2'` 并实现 `LanguageModelV2` 类型。这导致上层 `streamText` 在调用该模型时，未能正确进入其 `doStream` 实现，最终表现为请求返回空响应或“没有回复”。

其次，即使模型开始被正确调用，响应文本仍依赖对 Claude 交互式 TUI（终端界面）屏幕内容的抓取与拼接。该方案本质上基于 VT 屏幕渲染结果恢复文本，而不是读取 Claude CLI 的结构化 transcript 数据。在真实的大提示词、多轮历史、系统提示词和面板内容并存时，TUI 不同区域会在同一屏幕空间重叠刷新，导致抓取得到的文本混入系统提示、界面面板、状态行等非回答内容，形成用户可见的乱码、上下文污染与输出失真，例如回答中混入类似 “instructions You are a cat...” 等系统内容。

此外，为了把整段会话都“打字”输入到交互式 TUI，系统会将完整多轮上下文直接送入终端输入框。这在长上下文下带来了输入缓慢、提交不稳定、输入框膨胀以及附件处理可靠性下降等问题。后续修复将历史消息和系统提示迁移到 `--system-prompt` 参数，仅在 TUI 中输入最后一轮用户消息，以降低交互风险。

整体而言，本次事故并非单点 bug，而是由 **接口版本不匹配**、**错误的文本来源选择**、以及 **交互式输入策略不合理** 共同导致的复合型提供方故障。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-06-03 03:15 | 修复 `claude-subscription` 与 `ai` v6 的接口不兼容问题，迁移到 `LanguageModelV3` | `a4fed3e1` |
| 2026-06-03 11:51 | 修复响应文本来源，改为优先使用 Claude transcript JSONL 的干净文本，并调整 prompt 注入方式 | `1002008d` |
| 2026-06-03 14:56 | 修正文档/注释，清理实现说明中的陈旧描述，避免后续维护误判 | `e12541b7` |

## 根因分析

### 问题 1: 模型规范版本与 AI SDK 运行时不匹配，导致流式调用失效

**文件**: `electron/claude-cli-model.ts`

**问题**：  
`claude-subscription` 模型仍以 `LanguageModelV2` 形式实现，并声明 `specificationVersion: 'v2'`，而运行时依赖的 `ai` v6 已按 `LanguageModelV3` 进行驱动。  
这不是简单的类型声明不一致，而是**协议层契约不匹配**：上层框架根据 `specificationVersion` 和 V3 约定选择调用路径，结果 `doStream` 没有按预期被调用，出现请求成功发起但响应为空的现象。

```typescript
// 问题代码
import type {
    LanguageModelV2,
    LanguageModelV2CallOptions,
    LanguageModelV2CallWarning,
    LanguageModelV2Content,
    LanguageModelV2FinishReason,
    LanguageModelV2Prompt,
    LanguageModelV2StreamPart,
    LanguageModelV2Usage,
} from '@ai-sdk/provider';

function renderPrompt(prompt: LanguageModelV2Prompt, attachDir: string): RenderedPrompt {
    const systemParts: string[] = [];
    const warnings: LanguageModelV2CallWarning[] = [];
}

function mapFinishReason(stopReason: string | null | undefined, subtype?: string): LanguageModelV2FinishReason {
    if (subtype && subtype.startsWith('error')) {
        return subtype.includes('max_turns') ? 'length' : 'error';
    }
    switch (stopReason) {
        case 'end_turn':
        case 'stop_sequence':
            return 'stop';
        case 'max_tokens':
            return 'length';
        case 'tool_use':
            return 'tool-calls';
        case 'refusal':
            return 'content-filter';
        default:
            return 'stop';
    }
}

function mapUsage(u: ClaudeUsage | undefined): LanguageModelV2Usage {
    const input = u?.input_tokens ?? 0;
    const output = u?.output_tokens ?? 0;
    return {
        inputTokens: input,
        outputTokens: output,
        totalTokens: input + output,
        cachedInputTokens: u?.cache_read_input_tokens,
    };
}

function parseTranscript(transcriptPath: string): { text: string; usage: LanguageModelV2Usage; stopReason?: string } | null {

function runClaude(modelId: string, options: LanguageModelV2CallOptions): ReadableStream<LanguageModelV2StreamPart> {
    return new ReadableStream<LanguageModelV2StreamPart>({
```

以及模型创建部分：

```typescript
// 问题代码
export function createClaudeCliModel(modelId: string): LanguageModelV2 {
    return {
        specificationVersion: 'v2',
        provider: PROVIDER,
        modelId,
        supportedUrls: {},

        async doStream(options: LanguageModelV2CallOptions) {
            return { stream: runClaude(modelId, options) };
        },

        async doGenerate(options: LanguageModelV2CallOptions) {
            const stream = runClaude(modelId, options);
            const reader = stream.getReader();

            let text = '';
            const warnings: LanguageModelV2CallWarning[] = [];
            let finishReason: LanguageModelV2FinishReason = 'stop';
            let usage: LanguageModelV2Usage = mapUsage(undefined);

            const content: LanguageModelV2Content[] = [{ type: 'text', text }];
            return { content, finishReason, usage, warnings };
        },
    };
}
```

**修复**：  
将整个提供方完整迁移到 `LanguageModelV3`，包括：

- `specificationVersion` 从 `'v2'` 升级为 `'v3'`
- 所有输入/输出类型切换到 `LanguageModelV3*`
- `finishReason` 改为 V3 的 `{ unified, raw }` 结构
- `usage` 改为 V3 的结构化 token 统计
- warning 类型从 v2 的“自由文本”迁移到 V3 的 `SharedV3Warning`

```typescript
// 修复代码
import type {
    LanguageModelV3,
    LanguageModelV3CallOptions,
    LanguageModelV3Content,
    LanguageModelV3FinishReason,
    LanguageModelV3Prompt,
    LanguageModelV3StreamPart,
    LanguageModelV3Usage,
    SharedV3Warning,
} from '@ai-sdk/provider';

function renderPrompt(prompt: LanguageModelV3Prompt, attachDir: string): RenderedPrompt {
    const systemParts: string[] = [];
    const warnings: SharedV3Warning[] = [];
}

function mapFinishReason(stopReason: string | null | undefined, subtype?: string): LanguageModelV3FinishReason {
    let unified: LanguageModelV3FinishReason['unified'];
    if (subtype && subtype.startsWith('error')) {
        unified = subtype.includes('max_turns') ? 'length' : 'error';
    } else {
        switch (stopReason) {
            case 'max_tokens':
                unified = 'length';
                break;
            case 'tool_use':
                unified = 'tool-calls';
                break;
            case 'refusal':
                unified = 'content-filter';
                break;
            case 'end_turn':
            case 'stop_sequence':
            default:
                unified = 'stop';
                break;
        }
    }
    return { unified, raw: stopReason ?? subtype ?? undefined };
}

function mapUsage(u: ClaudeUsage | undefined): LanguageModelV3Usage {
    const noCache = u?.input_tokens ?? 0;
    const cacheRead = u?.cache_read_input_tokens ?? 0;
    const cacheWrite = u?.cache_creation_input_tokens ?? 0;
    const output = u?.output_tokens ?? 0;
    return {
        inputTokens: { total: noCache + cacheRead + cacheWrite, noCache, cacheRead, cacheWrite },
        outputTokens: { total: output, text: output, reasoning: undefined },
    };
}

function parseTranscript(transcriptPath: string): { text: string; usage: LanguageModelV3Usage; stopReason?: string } | null {

function runClaude(modelId: string, options: LanguageModelV3CallOptions): ReadableStream<LanguageModelV3StreamPart> {
    return new ReadableStream<LanguageModelV3StreamPart>({
```

以及模型创建部分：

```typescript
// 修复代码
export function createClaudeCliModel(modelId: string): LanguageModelV3 {
    return {
        specificationVersion: 'v3',
        provider: PROVIDER,
        modelId,
        supportedUrls: {},

        async doStream(options: LanguageModelV3CallOptions) {
            return { stream: runClaude(modelId, options) };
        },

        async doGenerate(options: LanguageModelV3CallOptions) {
            const stream = runClaude(modelId, options);
            const reader = stream.getReader();

            let text = '';
            const warnings: SharedV3Warning[] = [];
            let finishReason: LanguageModelV3FinishReason = mapFinishReason('end_turn');
            let usage: LanguageModelV3Usage = mapUsage(undefined);

            const content: LanguageModelV3Content[] = [{ type: 'text', text }];
            return { content, finishReason, usage, warnings };
        },
    };
}
```

**根因本质**：  
这是一次典型的 **SDK 主版本升级后，提供方适配滞后** 导致的运行时失配问题。仅靠 TypeScript 编译通过不能保证 provider contract 正确，尤其是在模型驱动层，接口版本是“行为契约”，不是单纯类型别名。

---

### 问题 2: 依赖 TUI 屏幕抓取作为回复文本来源，导致输出被界面内容污染

**文件**: `electron/claude-cli-model.ts`

**问题**：  
原设计试图从 PTY + VT 屏幕模拟器中恢复 Claude 的“流式文本”，通过提取响应区域并对屏幕内容做 diff 来模拟 token streaming。  
这一策略在工程上存在致命缺陷：终端 TUI 是“渲染结果”，不是“语义数据源”。系统提示词、侧边栏、状态栏、工具输出、Chrome 文案、输入框边框等内容都可能占用或覆盖同一屏幕区域。对于长 prompt、多轮上下文或附件场景，屏幕重绘后文本不可逆，无法可靠地反推出模型原始回复。

提交说明中已经给出实际现象：用户看到的输出会混入类似系统提示词与面板内容，形成乱码和上下文泄漏。

以下是原先与该设计相匹配的注释与实现：

```typescript
// 问题代码
/**
 * The interactive TUI's clean data channel (the transcript JSONL) is written
 * once-per-message (no token streaming). To get token-level streaming we run a
 * minimal VT screen emulator over the PTY output and diff the rendered response
 * region. TRADE-OFF: the streamed text is the TUI's *rendered* form — Markdown
 * emphasis markers (`**bold**`) are lost and code blocks/tables are decorated;
 * prose + bullet lists reconstruct closely. Completion + token usage come from
 * the Stop hook + transcript.
 */

// ---------------------------------------------------------------------------
// Minimal VT screen emulator — reconstructs the on-screen text from the PTY
// byte stream so we can extract & diff the streaming response region.
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Response-region extraction from the reconstructed screen.
// claude's TUI renders each assistant turn after a `⏺` marker; tool calls also
// use `⏺ ToolName(...)`. The trailing input box / status spinner bound the region.
// ---------------------------------------------------------------------------

function isChromeLine(l: string): boolean {
    return (
        /^\s*[─━╭╮╰╯│┌┐└┘]/.test(l) ||
        /^\s*❯/.test(l) ||
        /^\s*⎿/.test(l) ||
        l.includes('Claude in Chrome') ||
        l.includes('Resume this session') ||
        /for agents\s*$/.test(l) ||
        /^\s*[✻✽✺✶✷✸✢✳✦✣✤✥❉❋✲∗*]\s/u.test(l) ||
        /\bfor \d+s\b/.test(l) ||
        /running stop hook/i.test(l) ||
        /esc to interrupt/i.test(l) ||
        /\(\s*\d+s\s*·/.test(l) ||
        /·\s*↓?\s*\d[\d.,]*\s*tokens/i.test(l) ||
        /\w+…\s*\(/.test(l)
    );
}

/** Extract the last assistant *text* block (skipping tool-call blocks) and de-wrap it. */
function extractResponse(screenText: string): string {
    const lines = screenText.split('\n');
    const blocks: string[][] = [];
    let cur: string[] | null = null;
    for (const l of lines) {
        if (l.startsWith(RESPONSE_MARKER)) {
            if (cur) blocks.push(cur);
            cur = [l];
            continue;
        }
        if (cur) {
            if (isChromeLine(l)) {
                blocks.push(cur);
                cur = null;
                continue;
            }
            cur.push(l);
        }
    }
    if (cur) blocks.push(cur);

    const TOOL_VERB =
        /^(Read|Reading|Search|Searching|Bash|Run|Running|Fetch|Fetching|Write|Writing|Edit|Editing|List|Listing|Glob|Globbing|Grep|Grepping|Update|Updating|Create|Creating|Web|Task|Launch|Launching)\b/;
    const textBlocks = blocks.filter(b => {
        const first = b[0].replace(new RegExp(`^${RESPONSE_MARKER}\\s?`), '').trim();
        if (/^[A-Z][\w-]*\(/.test(first)) return false;
        if (TOOL_VERB.test(first)) return false;
        if (/…\s*$/.test(first) && first.length < 45) return false;
        return true;
    });

    const chosen = textBlocks[textBlocks.length - 1];
    if (!chosen) return '';

    const norm = chosen.map((l, i) => (i === 0 ? l.replace(new RegExp(`^${RESPONSE_MARKER}\\s?`), '') : l.replace(/^\s{0,2}/, '')));
    const isNewBlock = (t: string) => /^([•‣◦]|\d+[.)]|[-*])\s/.test(t) || /^#{1,6}\s/.test(t) || /^>\s/.test(t);
    const result: string[] = [];
    for (const l of norm) {
        const t = l.trim();
        if (t === '') {
            if (result.length && result[result.length - 1] !== '') result.push('');
            continue;
        }
        const prev = result[result.length - 1];
        if (result.length === 0 || prev === '' || isNewBlock(t)) result.push(t);
        else result[result.length - 1] = `${prev} ${t}`;
    }
    return result
        .join('\n')
        .replace(/\n{3,}/g, '\n\n')
        .trim();
}
```

**修复**：  
将响应文本的权威来源切换为 Claude CLI 写入的 transcript JSONL（`~/.claude/projects/<cwd>/<session>.jsonl`）。  
此举意味着：

- 回复文本不再来自终端屏幕渲染
- transcript 提供的是 Claude 的结构化、干净、逐条消息落盘的原始输出
- VT 模拟器保留，但仅用于检测 trust dialog 与输入是否成功提交
- 文本输出正确性优先于“伪 token 级流式”体验

对应代码/注释修复如下：

```typescript
// 修复代码
/**
 * Response TEXT comes from the clean transcript JSONL that claude writes to
 * ~/.claude/projects/<cwd>/<session>.jsonl — NOT from scraping the TUI. (Scraping
 * the rendered screen interleaves the answer with system-prompt / panel content on
 * overlapping screen cells and is impossible to reliably de-interleave; the
 * transcript is the model's exact output.) TRADE-OFF: the transcript is written
 * once when the turn completes, so this is per-MESSAGE, not per-token — the reply
 * appears, clean and complete, after generation finishes. A minimal VT emulator is
 * still run, but only to detect the workspace-trust dialog and whether the prompt
 * was submitted (the submit watchdog).
 */

// PTY geometry. Text comes from the transcript, so this only affects the VT used
// for trust/submit detection; a roomy size keeps the input box recognisable.

// ---------------------------------------------------------------------------
// Minimal VT screen emulator — reconstructs the on-screen text from the PTY byte
// stream. Used only to detect the trust dialog and whether the typed prompt was
// submitted (the submit watchdog); response text comes from the transcript.
// ---------------------------------------------------------------------------

// The assistant-answer marker in claude's TUI. Used only to detect that generation
// has started (response TEXT itself comes from the clean transcript, not the screen).
const RESPONSE_MARKER = '⏺';
```

并删除了整套 `extractResponse` / `isChromeLine` 的屏幕文本提取逻辑。

**根因本质**：  
这不是解析实现不够完善，而是**数据源选型错误**。TUI 渲染层天然不适合作为准确文本来源；正确的做法应优先使用结构化 transcript 或 API 原始消息流。

---

### 问题 3: 将完整多轮会话“打字”输入 TUI，导致长上下文场景脆弱且提交不稳定

**文件**: `electron/claude-cli-model.ts`

**问题**：  
原 prompt 渲染逻辑会把整个历史会话展平后拼成一段大文本，再统一输入到交互式 TUI。对于较长对话（例如 30k token 量级）会出现以下问题：

- 输入动作耗时明显增加
- 终端输入框内文本过大，提交检测更脆弱
- 对附件路径与上下文混排时，Claude CLI 的 Read 触发行为不稳定
- 用户感知上表现为“卡住”“提交失败”“需要重试”或输出异常

原逻辑如下：

```typescript
// 问题代码
const out: string[] = [];
let firstTurn = true;
for (const msg of conv) {
    const label = msg.role === 'assistant' ? 'Assistant' : 'Human';
    const seg: string[] = [];

    if (msg.role === 'tool') {
        const text = msg.content
            .map(p => {
                const output = p.type === 'tool-result' ? (p.output as { type?: string; value?: unknown } | undefined) : undefined;
                const value = output && 'value' in output ? output.value : output;
                return typeof value === 'string' ? value : JSON.stringify(value);
            })
            .join('\n')
            .trim();
        if (text) seg.push(`[Tool result]\n${text}`);
    }

    const segText = seg.join('\n').trim();
    if (!segText) continue;
    out.push(multiTurn ? `${label}: ${segText}` : segText);
    firstTurn = false;
}
void firstTurn;

return { system: systemParts.join('\n\n') || DEFAULT_SYSTEM_PROMPT, promptText: out.join('\n\n'), hasAttachments, warnings };
```

**修复**：  
重构 `renderPrompt`：

- 历史消息与系统提示词通过 `--system-prompt` 传入 CLI
- 仅将最后一轮用户消息（以及必要附件路径）输入 TUI
- 对历史中的附件仅保留占位说明，不再重复写盘/触发 Read
- typed 输入规模显著缩小，提高提交成功率与交互稳定性

```typescript
// 修复代码
type ConvMsg = (typeof conv)[number];
// Render one message to plain text. `writeAttachments` controls whether file
// parts are written to disk + referenced for the Read tool (only for the typed
// turn) vs. summarised as a placeholder (for history that goes into the prompt).
const renderMessage = (msg: ConvMsg, writeAttachments: boolean): string => {
    const seg: string[] = [];
    if (msg.role === 'tool') {
        const text = msg.content
            .map(p => {
                const output = p.type === 'tool-result' ? (p.output as { type?: string; value?: unknown } | undefined) : undefined;
                const value = output && 'value' in output ? output.value : output;
                return typeof value === 'string' ? value : JSON.stringify(value);
            })
            .join('\n')
            .trim();
        if (text) seg.push(`[Tool result]\n${text}`);
    }

    return seg.join('\n').trim();
};

const label = (m: ConvMsg) => (m.role === 'assistant' ? 'Assistant' : 'Human');

let lastUserIdx = -1;
for (let i = 0; i < conv.length; i++) if (conv[i].role === 'user') lastUserIdx = i;
if (lastUserIdx < 0) lastUserIdx = conv.length - 1;

const historyMsgs = conv.slice(0, lastUserIdx);
const typedMsgs = conv.slice(lastUserIdx);

const historyText = historyMsgs
    .map(m => {
        const t = renderMessage(m, false);
        return t ? `${label(m)}: ${t}` : '';
    })
    .filter(Boolean)
    .join('\n\n');

const typedText = typedMsgs
    .map(m => {
        const t = renderMessage(m, true);
        if (!t) return '';
        return typedMsgs.length > 1 ? `${label(m)}: ${t}` : t;
    })
    .filter(Boolean)
    .join('\n\n');

let system = systemParts.join('\n\n');
if (historyText) system = `${system}${system ? '\n\n' : ''}# Conversation so far\n${historyText}`;

return { system: system || DEFAULT_SYSTEM_PROMPT, promptText: typedText || 'Respond now.', hasAttachments, warnings };
```

**根因本质**：  
这是一个典型的**把“传输通道”当“上下文存储”使用**的问题。交互式 TUI 输入框不适合承载完整历史，它应只承载本轮必要输入，而历史上下文应通过更稳定、结构化的机制传递。

---

### 问题 4: V3 语义对象未完整适配，usage / finishReason / warning 表示不符合新约定

**文件**: `electron/claude-cli-model.ts`

**问题**：  
即使完成最基本的 V2 → V3 类型替换，如果仍保留旧版 usage、finishReason、warning 结构，也会造成上层框架统计异常、结束原因缺失或 warning 无法标准化展示。  
这类问题往往不直接表现为“请求失败”，但会导致监控、前端展示、调用链行为不一致。

原实现中的问题包括：

1. `finishReason` 仍返回字符串，而不是 V3 的结构对象  
2. `usage` 仍为扁平 token 计数  
3. warning 仍使用 v2 风格 `{ type: 'other', message }`

```typescript
// 问题代码
warnings.push({ type: 'other', message: `Attachment (${mediaType || 'unknown type'}) is not supported and was skipped.` });

warnings.push({ type: 'other', message: `Could not read attachment data (${mediaType}); it was skipped.` });

warnings.push({ type: 'other', message: `Failed to write attachment to disk; it was skipped.` });

warnings.push({
    type: 'other',
    message: `Claude Subscription (CLI) runs as a chat model; ${options.tools.length} caller tool definition(s) are ignored.`,
});
```

**修复**：  
统一迁移到 V3 约定：

- `warning` 改为 `SharedV3Warning`
- `type: 'unsupported'`
- 明确标注 `feature` 与 `details`
- `usage` 与 `finishReason` 改为 V3 结构化对象

```typescript
// 修复代码
warnings.push({
    type: 'unsupported',
    feature: 'attachment',
    details: `Attachment (${mediaType || 'unknown type'}) is not supported and was skipped.`,
});

warnings.push({
    type: 'unsupported',
    feature: 'attachment',
    details: `Could not read attachment data (${mediaType}); it was skipped.`,
});

warnings.push({ type: 'unsupported', feature: 'attachment', details: `Failed to write attachment to disk; it was skipped.` });

warnings.push({
    type: 'unsupported',
    feature: 'tools',
    details: `Claude Subscription (CLI) runs as a chat model; ${options.tools.length} caller tool definition(s) are ignored.`,
});
```

**根因本质**：  
主版本迁移时，只做“接口签名层迁移”是不够的，必须做**语义模型迁移**。usage、finishReason、warning 这些结构是 SDK 的“行为协议”，不仅影响编译，还影响监控、计费、前端状态和兼容性。

---

### 问题 5: 代码注释与实现语义脱节，增加了后续维护与误判风险

**文件**: `electron/claude-cli-model.ts`

**问题**：  
在第二次修复后，代码注释仍残留“文本来自 transcript”之类描述，但后续状态又发生变化，导致注释与真实实现不一致。  
虽然这次提交 `e12541b7` 是文档修正，不直接改变运行逻辑，但它揭示出一个重要维护问题：**复杂提供方实现对注释高度依赖，若注释陈旧，会误导后续排障和回归判断**。

修复前的注释：

```typescript
// 问题代码
// PTY geometry. Text comes from the transcript, so this only affects the VT used
// for trust/submit detection; a roomy size keeps the input box recognisable.

// ---------------------------------------------------------------------------
// Minimal VT screen emulator — reconstructs the on-screen text from the PTY byte
// stream. Used only to detect the trust dialog and whether the typed prompt was
// submitted (the submit watchdog); response text comes from the transcript.
// ---------------------------------------------------------------------------
```

修复后的注释：

```typescript
// 修复代码
// PTY geometry. Wide cols reduce hard-wrapping of the scraped response; tall rows
// keep the response from scrolling out of the emulated screen.

// ---------------------------------------------------------------------------
// Minimal VT screen emulator — reconstructs the on-screen text from the PTY byte
// stream so the response region can be scraped/diffed for streaming, and so the
// trust dialog + submit state can be detected.
// ---------------------------------------------------------------------------
```

**根因本质**：  
对于集成外部 CLI、TTY、transcript、流式适配等多种机制的复杂代码，注释本身就是“运维资产”。文档与实现漂移会直接降低修复效率，并可能在未来重复引入同类问题。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `a4fed3e1` | fix(providers): make claude-subscription model LanguageModelV3 (ai v6) |
| `1002008d` | fix(providers): use clean transcript text for claude-subscription, not TUI scraping |
| `e12541b7` | docs(providers): fix stale comments in claude-cli-model (scrape, not transcript) |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **无回复/空响应** | 严重 | `claude-subscription` 在 `ai` v6 下未正确进入 `doStream`，用户请求可能直接表现为没有任何回答 |
| **回答内容污染** | 高 | 在长 prompt、多轮对话下，回复可能混入系统提示词、面板文案或 TUI 渲染残留内容 |
| **输出失真/乱码** | 高 | 抓取 TUI 渲染文本导致内容错位、拼接错误、Markdown/结构信息丢失 |
| **长上下文稳定性下降** | 中 | 将完整历史输入 TUI 导致提交缓慢、输入框膨胀、可靠性下降 |
| **附件场景不稳定** | 中 | 附件路径与历史会话混排时，Read 工具触发和上下文表达更容易异常 |
| **监控与统计偏差** | 中 | V2 风格 usage / finishReason / warning 导致上层行为语义与 SDK 期望不一致 |

## 经验教训

### 1. SDK 主版本升级必须做“行为契约验证”，不能只做类型迁移

这次问题的根本教训是：Provider 适配不能停留在编译层面。  
`specificationVersion`、`doStream`、`usage`、`finishReason`、warning 结构都属于运行时契约。即使 TypeScript 没报错，运行时仍可能完全不调用核心路径。

**行动项**: 为所有自定义 provider 增加“最小流式调用验证测试”，覆盖 `streamText`、`generateText`、finishReason、usage 断言。

### 2. 不要把渲染层当作数据源

TUI/浏览器/终端画面属于展示层，天然会引入重绘、截断、换行、叠层与非语义内容。  
一旦存在 transcript、JSONL、结构化事件流等原始数据通道，应优先使用这些通道作为业务真相来源。

**行动项**: 建立外部 CLI 集成规范：优先级为 API/事件流 > transcript/log > UI scrape，禁止在无豁免说明的情况下把 scrape 作为主数据源。

### 3. 长上下文传输应区分“历史上下文承载”与“本轮交互输入”

完整历史适合通过系统参数、上下文文件、结构化协议传递，而不是全部塞进交互式输入框。  
把 TUI 输入框当作上下文总线，会直接带来性能与可靠性问题。

**行动项**: 为所有基于 PTY/TUI 的模型接入制定统一策略：仅在交互通道中传输本轮输入，历史会话走结构化参数或可校验缓存。

### 4. 注释和实现必须同步维护

第三个提交虽然只改注释，但其价值在于防止未来排障时继续基于错误认知做分析。对于复杂集成代码，注释漂移本身是一种隐性事故源。

**行动项**: 在涉及架构策略变化的 PR 中，将“注释/文档同步检查”加入 Review Checklist。

## 预防措施

### 短期
- [ ] 为 `claude-subscription` 添加端到端回归测试，覆盖 `/api/chat/completions` 的流式与非流式路径
- [ ] 增加 provider 契约测试，验证 `specificationVersion` 与运行时 SDK 版本的一致性
- [ ] 为长上下文、多轮历史、系统提示词、附件场景增加集成测试样例
- [ ] 在 provider 层增加响应来源日志，记录当前文本是来自 transcript、scrape 还是其他后备通道
- [ ] 为 `usage`、`finishReason`、warnings 增加结构断言，防止未来再次发生“类型迁移不完整”

### 长期
- [ ] 建立统一的 Provider Compatibility Matrix，跟踪各 provider 对 `ai` SDK 主版本的适配状态
- [ ] 重构 Claude CLI 接入层，明确“控制通道（PTY）”与“数据通道（transcript/structured events）”职责分离
- [ ] 为外部 CLI 集成引入故障注入测试，包括超长上下文、屏幕重绘、附件写盘失败、trust dialog 等场景
- [ ] 在 CI 中增加“真实 provider smoke test”，避免仅依赖 mock 或类型检查
- [ ] 建立注释与实现一致性审查流程，架构说明变化必须在代码、文档、测试中同步体现

## 相关文档

- `electron/claude-cli-model.ts` - Claude Subscription 提供方的核心实现，包含 V2/V3 适配、prompt 渲染、PTY/TUI 交互、transcript 解析、usage/finishReason/warning 映射逻辑