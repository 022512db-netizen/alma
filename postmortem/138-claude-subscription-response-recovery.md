# Postmortem: Claude 订阅回复抓取与转录补全问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-138 |
| **严重级别** | P1 - 高优先级（核心回复内容错误/不完整） |
| **影响范围** | 所有使用 `claude-subscription` 提供商、依赖 Claude CLI Ink TUI 抓取流式输出的用户，尤其是长回复、Markdown 富文本回复、带附件或显示底部状态栏的会话 |
| **发生时间** | 2026-06-03 13:06 ~ 2026-06-03 16:02 |
| **持续时间** | 约 2 小时 56 分钟 |
| **修复 Commits** | 4 个 |

## 事故描述

本次事故发生在 `claude-subscription` provider 的回复获取链路中。系统为了支持 Claude 订阅模式下的“近实时流式输出”，采用了驱动 Claude CLI 的 Ink TUI 并从虚拟终端屏幕中抓取 `⏺` 响应块的方式生成 `text-delta`。这一实现存在多层问题：

1. **TUI 抓取内容混入界面 chrome**：底部 effort 选择器、权限模式提示等状态栏文本被误识别为模型回复的一部分，污染最终展示与存储内容。
2. **长回复被截断**：当回复内容较长、`⏺` 响应块从模拟屏幕可视区域滚出后，基于“公共前缀 diff”的流式增量算法失去连续性，导致只保留了开头几十个字符。
3. **转录补全逻辑不兼容 Markdown 渲染差异**：TUI 抓取的是“渲染后的文本”，而 transcript JSONL 中保存的是“原始 Markdown”。例如 `**标题**` 在 TUI 中会显示为纯文本标题，在 transcript 中则仍保留 `**`。此前的补全逻辑仅忽略空白字符，导致前缀判断在第一个 Markdown 标记处失效，未能在 finalize 阶段正确补齐剩余内容。
4. **回复抓取策略对 TUI 布局高度敏感**：如果将完整长对话直接“键入”输入框，会造成输入框跨多行渲染，并与响应区在终端网格中重叠，形成文本交织和抓取污染。虽然首个提交已通过“只输入一行 trigger、将完整上下文改走 `--system-prompt`”显著改善了问题，但随后仍暴露出 footer 污染与长回复滚屏截断两个后续缺陷。

用户层面的表现包括：回复末尾混入 `◉ xhigh · /effort` 等 UI 文本、长文章/故事/多段回答只保存了标题和开头几行、最终落库内容与实际模型输出不一致，严重影响可读性、可靠性以及用户对 Claude 订阅模式的信任。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-06-03 13:06 | feat(providers): clean TUI-scraped streaming for claude-subscription via tiny typed input | `b1460a1c` |
| 2026-06-03 15:32 | fix(providers): exclude effort/permission TUI footer from scraped response | `d0728fad` |
| 2026-06-03 15:43 | fix(providers): complete long claude-subscription replies from transcript | `e124c928` |
| 2026-06-03 16:02 | fix(providers): markdown-aware transcript reconciliation for long replies | `541e0286` |

## 根因分析

### 核心问题：将“终端渲染结果”当作稳定数据源，但其本质上是非结构化、易受布局影响的 UI 输出

本事故的本质不是单一 bug，而是**把 Ink TUI 的屏幕渲染结果作为流式内容源**时，缺乏对以下现实差异的完整建模：

- **终端屏幕是可滚动且会覆盖重绘的**
- **TUI 的输入区、回复区、状态栏共享同一个字符网格**
- **屏幕上看到的是渲染后的文本，不是原始模型输出**
- **最终 transcript 才是权威数据源，但其格式与 TUI 渲染文本不完全等价**

因此，任何基于屏幕抓取的流式实现，如果没有：
1. 严格隔离输入区与输出区；
2. 明确识别和剔除 chrome/status/footer；
3. 在 finalize 阶段用 transcript 做权威对账；
4. 对 Markdown 渲染差异做归一化比较；

就会出现“看似能流式输出，但最终内容不可靠”的问题。

---

### 问题 1：将完整对话键入 TUI 输入框，导致输入区与响应区在 VT 网格中重叠

**文件**: `electron/claude-cli-model.ts`

**问题**：  
早期方案会把较长的对话内容直接输入到 TUI 中。对于 30k token 级别上下文，这会让输入框占据多行，并在终端屏幕重绘时与回复区域发生视觉/字符层面的重叠。结果是抓取出来的 `⏺` 响应块混入输入框内容、系统提示文本和面板残留，导致“流式回复内容脏污、错乱”。

```typescript
// 问题代码
// Only the final user turn is TYPED into the TUI; all prior turns + the system
// prompt go via `--system-prompt` (a CLI arg). Typing the whole (often 30k-token)
// conversation would be slow and unreliable to submit. Response TEXT comes from the
// clean transcript JSONL, not the scraped TUI, so the typed input size no longer
// affects correctness — it just needs to carry the latest turn + attachment paths.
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

**修复**：  
将**完整会话**（system + 所有 turn）统一通过 `--system-prompt` 传入，只在 TUI 中输入一行极短 trigger：`Respond now.`。  
这样输入框始终保持单行，不再与响应区域重叠。附件路径仍通过最后一轮消息写入磁盘后拼接到 trigger 中，以便 `Read` 工具读取。

```typescript
// 修复代码
// CRITICAL: the ENTIRE conversation (system + every turn) goes via `--system-prompt`
// (a CLI arg); the TUI is fed only a one-line trigger ("Respond now."). Typing the
// real (often 30k-token) prompt makes the input box render across many rows whose
// redraw OVERLAPS the response area in the VT grid, interleaving the answer with
// input-box text (garbled scrape). A one-line input keeps the box tiny so the
// scraped response stays clean. Attachments are written from the last turn and
// their Read-paths appended to the trigger so the model loads them.
let lastUserIdx = -1;
for (let i = 0; i < conv.length; i++) if (conv[i].role === 'user') lastUserIdx = i;
if (lastUserIdx < 0) lastUserIdx = conv.length - 1;

// Render every turn into the conversation transcript. The last turn writes its
// attachments to disk (writeAttachments=true) so we can reference their paths.
const convText = conv
    .map((m, i) => {
        const t = renderMessage(m, i === lastUserIdx);
        return t ? `${label(m)}: ${t}` : '';
    })
    .filter(Boolean)
    .join('\n\n');

let system = systemParts.join('\n\n');
if (convText) {
    const lastLabel = label(conv[lastUserIdx]);
    system = `${system}${system ? '\n\n' : ''}# Conversation\n${convText}\n\nRespond to the most recent ${lastLabel} message above. Output only your reply, nothing else.`;
}

// The typed trigger. Append attachment Read-paths so the model loads them.
const attachRefs = hasAttachments ? (convText.match(/\(Read the[^)]*\)/g) || []).join(' ') : '';
const promptText = attachRefs ? `Respond now. ${attachRefs}` : 'Respond now.';

return { system: system || DEFAULT_SYSTEM_PROMPT, promptText, hasAttachments, warnings };
```

---

### 问题 2：屏幕抓取未正确区分“模型回复”与“TUI 底部状态栏/权限栏”

**文件**: `electron/claude-cli-model.ts`

**问题**：  
在从虚拟终端屏幕中提取 `⏺` 回复块时，代码虽然已有 `isChromeLine` 用于识别边框、spinner、输入框等 chrome，但未覆盖底部 effort selector 和 permission mode 文本。因此诸如：

- `◉ xhigh · /effort`
- `bypass permissions`
- `⏵⏵`

会被错误视为回复正文的一部分，造成用户看到的答案末尾出现系统 UI 文本。

```typescript
// 问题代码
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
```

**修复**：  
扩展 `isChromeLine` 的识别规则，将底部栏 effort 选择器、permission mode 指示器等明确列为 chrome。一旦匹配这些行，即结束当前 `⏺` 文本块，避免 footer 泄漏进回复内容。

```typescript
// 修复代码
function isChromeLine(l: string): boolean {
    return (
        /^\s*[─━╭╮╰╯│┌┐└┘]/.test(l) ||
        /^\s*❯/.test(l) ||
        /^\s*⎿/.test(l) ||
        l.includes('Claude in Chrome') ||
        l.includes('Resume this session') ||
        /for agents\s*$/.test(l) ||
        // bottom-bar indicators: effort selector ("◉ xhigh · /effort"), permission mode
        /^\s*◉/.test(l) ||
        /·\s*\/effort\b/.test(l) ||
        /\bbypass permissions\b/i.test(l) ||
        /⏵⏵/.test(l) ||
        // status / spinner line (rotating glyph + content signals)
        /^\s*[✻✽✺✶✷✸✢✳✦✣✤✥❉❋✲∗*]\s/u.test(l) ||
        /\bfor \d+s\b/.test(l) ||
        /running stop hook/i.test(l) ||
        /esc to interrupt/i.test(l) ||
        /\(\s*\d+s\s*·/.test(l) ||
        /·\s*↓?\s*\d[\d.,]*\s*tokens/i.test(l) ||
        /\w+…\s*\(/.test(l)
    );
}
```

---

### 问题 3：长回复滚出可视屏幕后，基于公共前缀的流式增量算法停止推进

**文件**: `electron/claude-cli-model.ts`

**问题**：  
流式抓取逻辑依赖以下假设：从屏幕中提取的完整回复文本 `full` 始终以已发送文本 `emitted` 为前缀，因此只需发送 `full.slice(emitted.length)` 作为 delta。

```typescript
// 问题代码
const pumpResponse = () => {
    if (finished) return;
    const full = extractResponse(screen.text());
    if (!full || !full.startsWith(emitted)) return; // wait for stable growth
    const delta = full.slice(emitted.length);
    if (!delta) return;
    if (!textOpen) {
        controller.enqueue({ type: 'text-start', id: textId });
        textOpen = true;
    }
    controller.enqueue({ type: 'text-delta', id: textId, delta });
    emitted = full;
};
```

当长回复继续生成并发生滚屏时，模拟屏幕中的 `⏺` 区块只保留尾部可见内容，前缀不再等于此前已发送的 `emitted`。此时 `full.startsWith(emitted)` 失败，`pumpResponse()` 不再产生新 delta，最终只保存了开头部分内容。

**修复**：  
在 finalize 阶段引入 transcript JSONL 对账逻辑。若已流出的 `emitted`（忽略空白）是 transcript 全文的前缀，则从 transcript 中找到剩余 tail 继续补发，确保长回复完整落库。

```typescript
// 修复代码
if (!emitted) {
    emitClean(parsed.text);
} else {
    const emittedNoWs = emitted.replace(/\s/g, '');
    const fullNoWs = parsed.text.replace(/\s/g, '');
    if (fullNoWs.length > emittedNoWs.length && fullNoWs.startsWith(emittedNoWs)) {
        // walk the raw transcript past `emittedNoWs.length` non-ws chars
        let nonWs = 0;
        let pos = 0;
        while (pos < parsed.text.length && nonWs < emittedNoWs.length) {
            if (!/\s/.test(parsed.text[pos])) nonWs++;
            pos++;
        }
        const tail = parsed.text.slice(pos);
        if (tail.trim()) {
            if (!textOpen) {
                controller.enqueue({ type: 'text-start', id: textId });
                textOpen = true;
            }
            controller.enqueue({ type: 'text-delta', id: textId, delta: tail });
            emitted = parsed.text;
        }
    }
}
```

这一步的设计意义在于：  
**流式抓取只负责“尽量实时”，transcript 才负责“最终正确性”**。对于滚屏、重绘等天然不稳定场景，最终必须由权威持久化源兜底。

---

### 问题 4：转录补全仅忽略空白字符，未处理 Markdown 渲染差异，导致前缀判断误失败

**文件**: `electron/claude-cli-model.ts`

**问题**：  
上一版补全逻辑已能处理“换行/空格差异”，但仍默认 TUI 抓取文本与 transcript 在内容字符上是一致的。实际上并非如此：

- transcript：`**Bold Title**`
- TUI 渲染抓取：`Bold Title`

也即，TUI 抓取的是“渲染结果”，transcript 保存的是“原始 Markdown”。  
因此在第一个 `*`、`#`、`>`、反引号等 Markdown 标记处，两者就会出现分歧，导致 `startsWith` 判断失败，长回复仍然无法补齐。

```typescript
// 问题代码
const emittedNoWs = emitted.replace(/\s/g, '');
const fullNoWs = parsed.text.replace(/\s/g, '');
if (fullNoWs.length > emittedNoWs.length && fullNoWs.startsWith(emittedNoWs)) {
    // walk the raw transcript past `emittedNoWs.length` non-ws chars
    let nonWs = 0;
    let pos = 0;
    while (pos < parsed.text.length && nonWs < emittedNoWs.length) {
        if (!/\s/.test(parsed.text[pos])) nonWs++;
        pos++;
    }
    const tail = parsed.text.slice(pos);
    if (tail.trim()) {
        if (!textOpen) {
            controller.enqueue({ type: 'text-start', id: textId });
            textOpen = true;
        }
        controller.enqueue({ type: 'text-delta', id: textId, delta: tail });
        emitted = parsed.text;
    }
}
```

**修复**：  
将“前缀比较”和“定位 transcript 补发起点”都升级为**忽略空白 + 忽略常见 Markdown 标记**。同时在拼接 seam 时去掉可能残留的前导 closing markers（如 `**` 的后半段），避免补发内容开头出现孤立 Markdown 符号。

```typescript
// 修复代码
// Compare ignoring whitespace AND markdown markers: the scrape
// is the TUI's RENDERED form (e.g. `**bold**` → plain, headings
// lose `#`), while the transcript keeps raw markdown. Strip both
// of `* _ ` ~ # >` + whitespace before the prefix check.
const INSIG = /[\s*_`~#>]/;
const strip = (s: string) => s.replace(/[\s*_`~#>]/g, '');
const emittedSig = strip(emitted);
const fullSig = strip(parsed.text);
if (fullSig.length > emittedSig.length && fullSig.startsWith(emittedSig)) {
    // walk the raw transcript past `emittedSig.length` significant chars
    let sig = 0;
    let pos = 0;
    while (pos < parsed.text.length && sig < emittedSig.length) {
        if (!INSIG.test(parsed.text[pos])) sig++;
        pos++;
    }
    const tail = parsed.text.slice(pos).replace(/^[*_`~]+/, ''); // drop stray closing markers
    if (tail.trim()) {
        if (!textOpen) {
            controller.enqueue({ type: 'text-start', id: textId });
            textOpen = true;
        }
        controller.enqueue({ type: 'text-delta', id: textId, delta: tail });
        emitted = parsed.text;
    }
}
```

---

### 问题 5：系统缺少“流式抓取”和“权威 transcript”之间的清晰职责边界

**文件**: `electron/claude-cli-model.ts`

**问题**：  
从提交演进可以看出，系统最初在“完全依赖 transcript（准确但不实时）”和“依赖 TUI 抓取（实时但不稳定）”之间切换。事故暴露出一个架构问题：没有在代码层面明确定义：

- 什么情况下以 TUI 抓取为准？
- 什么情况下必须由 transcript 覆写或补齐？
- 抓取到的是“渲染文本”，而 transcript 是“原始文本”，它们如何对齐？

这导致实现容易落入“流式看起来工作了，但完成态不可靠”的陷阱。

```typescript
// 问题代码
// Fallback: stream the clean transcript text once (used only if the scrape
// produced nothing).
const emitClean = (text: string) => {
    if (!text || emitted) return;
    if (!textOpen) {
        controller.enqueue({ type: 'text-start', id: textId });
        textOpen = true;
    }
    controller.enqueue({ type: 'text-delta', id: textId, delta: text });
    emitted = text;
};
```

这个逻辑只在“完全没抓到任何内容”时使用 transcript，无法覆盖“抓到了一部分，但后半段丢失”的主故障路径。

**修复**：  
在 finalize 阶段显式调用 `pumpResponse()` 进行最后一次冲刷，并将 transcript 从“仅零输出兜底”提升为“最终一致性校验与补齐”的权威来源：

```typescript
// 修复代码
const finalize = (transcriptPath: string | null) => {
    if (finished) return;
    pumpResponse(); // flush any last scraped delta
    let usage: LanguageModelV3Usage = mapUsage(undefined);
    let stopReason: string | undefined;
    if (transcriptPath) {
        // ...
        if (parsed && parsed.text) {
            usage = parsed.usage;
            stopReason = parsed.stopReason;
            emitClean(parsed.text); // fallback only (no-op if scrape already emitted)
            break;
        }
    }
};
```

以及在停止分支中也补充了一次冲刷：

```typescript
// 修复代码
if (stopping) {
    pumpResponse();
    // Finalize once the PTY has been quiet for a beat (transcript flushed).
}
```

虽然上述片段仍保留 `emitClean(parsed.text)` 的 fallback 语义，但后续补丁已在该位置加入“前缀校验 + transcript tail 补发”逻辑，正式建立了**实时抓取 + 完成态对账**的双源机制。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b1460a1c` | feat(providers): clean TUI-scraped streaming for claude-subscription via tiny typed input |
| `d0728fad` | fix(providers): exclude effort/permission TUI footer from scraped response |
| `e124c928` | fix(providers): complete long claude-subscription replies from transcript |
| `541e0286` | fix(providers): markdown-aware transcript reconciliation for long replies |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **回复内容污染** | 高 | 回复末尾可能混入 `◉ xhigh · /effort`、权限模式等 TUI 底栏文字 |
| **回复截断** | 严重 | 长回复可能只保存标题或前几行，后续内容完全丢失 |
| **Markdown 失真补全失败** | 高 | 带加粗、标题、引用、代码标记的长回复无法通过 transcript 正确补齐 |
| **流式与最终结果不一致** | 高 | 用户在界面看到的实时输出与最终落库存储内容不一致 |
| **可读性下降** | 中 | TUI 渲染文本会丢失 Markdown 标记，代码块/表格以装饰性形式呈现 |
| **附件场景脆弱性** | 中 | 带附件会话依赖 trigger + Read 路径拼接，若抓取不稳更难判断问题来源 |

## 经验教训

### 1. 终端 UI 抓取不能被视为权威数据源

终端屏幕是渲染层，不是结构化接口。它会受到滚屏、布局变化、状态栏、输入框、重绘策略等影响。把它直接当作最终内容来源，必然引入不稳定性。

**行动项**: 统一规定：TUI/VT 抓取仅用于“实时体验”，最终完成态必须经过 transcript 或等价权威源校验。

### 2. “看起来像文本一致”不等于“语义一致”

TUI 抓取到的是渲染结果，transcript 保存的是原始 Markdown。二者在视觉上相似，但字符级并不一致。仅忽略空白字符的比较策略过于脆弱，无法覆盖 Markdown、装饰符、标题层级等转换。

**行动项**: 建立“渲染文本 ↔ 原始文本”的标准归一化策略，并为 Markdown、代码块、列表、引用等格式建立测试样例。

### 3. 流式算法必须为滚屏和窗口裁剪设计

公共前缀 diff 适用于“同一字符串持续增长”的场景，但不适用于“可视窗口截断后只保留尾部内容”的屏幕抓取场景。  
这不是实现细节问题，而是算法假设与数据源性质不匹配。

**行动项**: 对所有基于屏幕抓取的流式算法进行设计审查，明确其在滚屏、裁剪、重绘下的行为边界，并增加 finalize 对账机制作为标准配置。

### 4. Chrome 识别规则需要持续演进，并配套回归样本

TUI 界面元素不是固定不变的，状态栏、权限提示、effort 选择器、spinner 文案都可能变化。仅凭少量正则匹配容易遗漏新的 UI 元素，从而污染回复。

**行动项**: 建立真实 TUI screen dump 样本库，对 `extractResponse()` / `isChromeLine()` 做快照回归测试。

## 预防措施

### 短期
- [ ] 为 `claude-subscription` 增加长回复回归测试，覆盖 500+、1000+、多段落、滚屏场景
- [ ] 增加 Markdown 富文本测试样例，覆盖 `**bold**`、标题、引用、代码块、列表
- [ ] 为 `extractResponse()` 建立 screen snapshot 测试，覆盖底部栏、权限模式、spinner、工具状态行
- [ ] 为 finalize 阶段增加日志：记录 scrape 长度、transcript 长度、是否发生补齐、补齐字符数

### 长期
- [ ] 重构 `claude-subscription` 输出管线，明确“实时渲染源”和“权威完成源”的双层架构
- [ ] 若上游能力允许，优先采用结构化事件流或 transcript tailing，减少对 VT 屏幕抓取的依赖
- [ ] 建立 provider 级别的一致性校验框架，对比 streamed text 与 finalized text 的偏差率
- [ ] 引入故障样本重放机制，使用真实 PTY 输出和 transcript 重放回归测试

## 相关文档

- `electron/claude-cli-model.ts` - `claude-subscription` provider 主实现，包含 TUI 抓取、prompt 渲染、reply 提取、finalize 对账与 transcript 补全逻辑