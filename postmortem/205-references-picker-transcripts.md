# Postmortem: 引用选择器与线程转录源修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-205 |
| **严重级别** | P3 - 一般（用户体验与引用来源保真缺陷） |
| **影响范围** | 使用 `@` 引用选择器查看分类后需要返回混合列表的用户；使用 `@thread --full`、`@message` 展开线程/消息转录的用户；依赖记录包预览进行结晶的用户；在 Focus 模式下打开模型选择器的用户 |
| **发生时间** | 2026-08-25 ~ 2026-08-25 |
| **持续时间** | 约 2 小时 24 分钟（首个修复至第二个修复提交窗口） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个独立的引用系统缺陷，以及一个附带的前端层级问题。

1. **引用选择器分类下钻后无法返回**  
   在 `@` 引用选择器中，点击“查看全部 Agent”等分类入口会将输入框文本改写为 `@agent:`，使选择器收窄到该分类。但收窄后，选择器头部仅以静态文本展示当前分类，没有返回混合列表的入口。用户唯一的选择是选中某个对象，或者按 Escape 退出整个选择器。也就是说，用户只是想浏览另一种分类，却必须放弃当前选择器并重新打开，严重打断引用搜索流程。

2. **线程转录将不同来源内容融合为单一来源段落**  
   `@thread --full` 展开线程时，一个 assistant 回合中的模型回复、子代理报告、工具调用结果被 `uiMessageText` 有损扁平化：只保留 `type === 'text'` 的文本片段，用裸换行拼接，并完全丢弃工具调用/结果部分。所有内容被放在同一个 `### assistant` 标题下，读者或模型无法区分哪些句子来自哪个来源。这会诱发“跨来源事实拼接”：例如回复说“本阶段加入了 FakePaidAdapter”，子代理报告说“PaidAdapter 定义在 paid.py”，融合后读者可能推断出“paid.py 定义了 FakePaidAdapter”——没有任何一个来源写过该结论。该问题同样影响 `@message` 全文、消息摘录、标题和记录包预览。

3. **Focus 模式输入框遮挡模型选择器**  
   附带问题：Focus 模式输入框位于 `z-[60]`，高于其打开的模型选择器（Radix popover 位于 body 层 `z-index: 50`），导致用户无法操作模型选择弹层。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-25 20:42 | 修复 `@` 引用选择器分类下钻后无返回路径，新增头部返回控件 | `f800bb01` |
| 2026-08-25 23:06 | 修复 `@thread`/`@message` 转录块级来源保留，新增转录渲染模块与回归测试；同时降低 Focus 模式输入框 z-index | `fc0428b7` |

## 根因分析

### 问题 1：引用选择器分类下钻缺少反向导航

**文件**: `src/components/references/ReferencePicker.tsx`、`src/components/ChatComposer.tsx`

**问题**：  
分类下钻通过将输入框文本从 `@` 改写为 `@agent:` 实现。这是一个单向状态转换：只有进入分类的处理器 `handleReferenceKindPick`，没有对应的离开分类处理器。选择器头部原本只是一个 `<span>`，仅展示分类图标和名称，无法点击。用户进入分类后，返回混合列表的唯一方式是 Escape，这会关闭整个选择器。

```tsx
// 问题代码 — ReferencePicker.tsx
<span className="flex items-center gap-1.5">
    {activeKind ? (
        <>
            <ReferenceKindIcon kind={activeKind.kind} size={12} />
            {kindLabel(activeKind.kind)}
        </>
    ) : (
        t('references.picker.title')
    )}
</span>
```

同时 `ChatComposer` 中只有进入分类的 `handleReferenceKindPick`，没有从 `@agent:` 还原为 `@` 的反向逻辑。

**修复**：  
在 `ChatComposer` 中新增 `handleReferenceKindClear`，找到当前 `@` 触发运行，删除 `@` 之后到光标前的内容（即 `agent:` 前缀），保留 `@`，保持选择器打开，并将光标放回 `@` 之后，让用户可以继续输入。`ReferencePicker` 新增 `onKindClear` prop，在处于分类下钻状态时，将头部从静态 `<span>` 改为可点击的 `<button>`，显示左箭头 + 分类名。

```tsx
// 修复代码 — ChatComposer.tsx
const handleReferenceKindClear = useCallback(() => {
    const textarea = internalTextareaRef.current;
    const current = inputRef.current;
    const caret = textarea && document.activeElement === textarea ? textarea.selectionStart : current.length;
    const before = current.slice(0, caret);
    const run = findReferenceTriggerRun(before, { allowSpaces: true });
    if (!run) {
        setRefSearchValue('');
        return;
    }
    const next = `${current.slice(0, run.start)}@${current.slice(caret)}`;
    const nextCaret = run.start + 1;
    onInputChange(next);
    setRefSearchValue('');
    setRefPickerOpen(true);
    setTimeout(() => {
        const node = internalTextareaRef.current;
        if (!node) return;
        node.focus();
        node.setSelectionRange(nextCaret, nextCaret);
    }, 0);
}, [onInputChange]);
```

```tsx
// 修复代码 — ReferencePicker.tsx
{activeKind && onKindClear ? (
    <button
        type="button"
        onClick={onKindClear}
        className="-ml-1 flex items-center gap-1.5 rounded-sm px-1 py-0.5 transition-colors hover:bg-foreground/5 hover:text-foreground"
        title={t('references.picker.back')}
    >
        <ChevronLeft size={12} className="shrink-0" />
        <ReferenceKindIcon kind={activeKind.kind} size={12} />
        {kindLabel(activeKind.kind)}
    </button>
) : (
    <span className="flex items-center gap-1.5">
        {activeKind ? (
            <>
                <ReferenceKindIcon kind={activeKind.kind} size={12} />
                {kindLabel(activeKind.kind)}
            </>
        ) : (
            t('references.picker.title')
        )}
    </span>
)}
```

### 问题 2：线程转录将有源块融合为单一来源段落

**文件**: `electron/references/providers.ts`、`electron/references/transcript.ts`（新增）、`electron/references/transcript.etest.ts`（新增）

**问题**：  
`providers.ts` 在生成线程全文、消息全文、摘录、标题和记录包预览时，均使用 `uiMessageText(message.message)`。该函数只保留 `type === 'text'` 片段，用裸换行连接，并丢弃所有工具/子代理/推理部分。最终一个 assistant 回合的多个来源块被拼成一段没有边界标识的散文。

例如：

```
### assistant — 2026-08-25T00:00:00Z
This phase adds FakePaidAdapter.
PaidAdapter Protocol is defined in research_router/paid.py.
Done.
```

读者无法识别第二句来自子代理报告而非模型回复，从而可能交叉绑定两个独立事实。

```typescript
// 问题代码 — providers.ts
function messageExcerpt(message: ChatMessage, max = 160): string {
    return clip(stripInlineReferences(uiMessageText(message.message)), max);
}

function messageTitle(message: ChatMessage): string {
    const text = stripInlineReferences(uiMessageText(message.message)).trim();
    const firstLine = text.split('\n').find(l => l.trim()) || '';
    return clip(firstLine, 60) || `${message.message.role} message`;
}
```

```typescript
// 问题代码 — providers.ts 中线程全文展开
const body = full
    ? messages.map(m => `### ${m.message.role} — ${m.createdAt}\n${stripInlineReferences(uiMessageText(m.message))}`).join('\n\n')
    : undefined;
```

```typescript
// 问题代码 — providers.ts 中消息全文
const text = stripInlineReferences(uiMessageText(message.message));
// ...
body: full ? text : undefined,
```

```typescript
// 问题代码 — providers.ts 中记录包预览
if (msg) previews.push(`- ${clip(stripInlineReferences(uiMessageText(msg.message)), 120)}`);
```

**修复**：  
新增 `electron/references/transcript.ts` 模块，将结构化消息按块渲染：

- 每个部分生成一个编号、带来源标签的块，例如 `[1 · reply]`、`[2 · subagent Explore — map the router]`、`[3 · tool Read]`。
- 工具调用和结果被保留并裁剪，不再被静默丢弃。
- Task 工具块按子代理名称标记，而非笼统的 `tool`。
- 推理部分继续排除，因为草稿不是回合正式支持的主张。
- 转录开头加上规则说明：单条主张必须由单个块独立支持，不得跨块组装。

`providers.ts` 改用 `excerptBlockText` 处理摘录/标题/预览，用 `renderTranscript`/`renderMessage` 处理全文展开。

```typescript
// 修复代码 — providers.ts
function excerptBlockText(message: ChatMessage): string {
    const blocks = messageBlocks(message.message);
    if (!blocks.length) return '';
    const reply = [...blocks].reverse().find(b => b.label === 'reply');
    return stripInlineReferences((reply ?? blocks[0]).text);
}

function messageExcerpt(message: ChatMessage, max = 160): string {
    return clip(excerptBlockText(message), max);
}
```

```typescript
// 修复代码 — providers.ts 中线程全文展开
const body = full ? renderTranscript(messages, stripInlineReferences) : undefined;
```

```typescript
// 修复代码 — providers.ts 中消息全文
const text = excerptBlockText(message);
// ...
body: full ? renderMessage(message.message.role, message.createdAt, messageBlocks(message.message), stripInlineReferences) : undefined,
```

```typescript
// 修复代码 — providers.ts 中记录包预览
if (msg) previews.push(`- ${clip(excerptBlockText(msg), 120)}`);
```

新增的 `transcript.ts` 核心结构如下：

```typescript
export interface TranscriptBlock {
    /** 1-based position within its message. Stable enough to cite. */
    index: number;
    /** Where this block came from: 'reply', 'tool Read', 'subagent Explore', … */
    label: string;
    /** Rendered content, already clipped. */
    text: string;
}

const MAX_TOOL_INPUT_CHARS = 600;
const MAX_TOOL_OUTPUT_CHARS = 2000;
```

在回归测试 `transcript.etest.ts` 中，明确验证了块来源分离：

```typescript
expect(blocks.map(b => b.label)).toEqual(['reply', 'subagent Explore — map the router', 'reply']);
expect(blocks[0].text).toContain('FakePaidAdapter');
expect(blocks[0].text).not.toContain('paid.py');
expect(blocks[1].text).toContain('paid.py');
expect(blocks[1].text).not.toContain('FakePaidAdapter');
```

### 问题 3：Focus 模式输入框 z-index 覆盖模型选择器

**文件**: `src/pages/Chat.tsx`

**问题**：  
Focus 模式 composer 位于 `z-[60]`，高于其自身打开的模型选择器（Radix popper 位于 body 层 `z-index: 50`）。用户在 Focus 模式下点击模型选择器后，弹层被输入框遮挡，无法正常操作。

**修复**：  
在运行应用中测量后，将 Focus 模式 composer 从 `z-[60]` 降至 `z-[45]`，使其高于 dock 和 rail，但低于 Radix popover。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `f800bb01` | fix(references): a way back out of a kind in the @ picker |
| `fc0428b7` | fix(references): @thread transcripts keep each block's source |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **引用选择器可用性** | 低 | 用户进入“全部 Agent/类型”等分类后无法返回混合列表；只能选择对象或按 Escape 放弃整个选择器 |
| **事实来源错误的可能性** | 高 | 模型回复、子代理报告、工具结果被融合为同一段落，AI 或读者可能跨来源拼接事实，生成不存在于任何单一来源的归属 |
| **转录完整性** | 中 | `@thread --full`、`@message` 全文转录丢弃工具调用和结果，用户无法看到实际执行过的工具与输出 |
| **摘录与预览保真度** | 中 | 消息摘录、标题和记录包预览同样使用融合文本，可能在结晶输入中复制来源拼接问题 |
| **Focus 模式交互** | 低 | Focus 模式输入框遮挡模型选择器，用户无法正常切换模型 |

## 经验教训

### 1. 面向 AI 的文本渲染必须保留来源边界，避免有损平坦化

结构化消息中的每个 part 都可能来自不同的执行主体：模型回复、子代理报告、工具调用结果。把它们用裸换行拼接并丢弃非文本部分，会消除来源边界，制造虚假的单一作者文本。在 RAG、引用展开和结晶场景中，这种平坦化会直接导致错误的跨来源推理。

**行动项**: 全面审查 `electron/references` 及各 provider 中所有 `uiMessageText` 调用，替换为基于 `messageBlocks`/`renderMessage`/`renderTranscript` 的块感知渲染。任何面向 AI 消费的转录文本，都不得将不同 provenance 的块合并为单一来源段落。

### 2. UI 下钻导航必须提供对称的返回路径

通过修改输入框文本进入分类下钻是一种可逆状态转换，但原始实现没有实现反向转换。Escape 退出整个选择器并不等价于返回上一级，因为它丢失了用户的浏览上下文和已输入状态。只有在设计阶段明确“进入”和“返回”两种操作，才能避免用户陷入死胡同。

**行动项**: 对所有 dropdown/picker 的分级导航进行交互审查，确保每个下钻动作都有对应的返回动作，并验证焦点、光标位置和搜索词状态是否可恢复。

### 3. 来源保真是渲染代码的核心正确性，而非仅文本格式

原有实现通过了基本文本渲染，但没有测试能发现“工具块被丢弃”和“两个事实被融合到同一作者名下”的问题。这是因为测试只关注输出是否包含文本，而没有验证来源边界。新增的 `transcript.etest.ts` 明确断言了 `FakePaidAdapter` 和 `paid.py` 出现在不同块中，这才是防止回归的关键。

**行动项**: 为结构化消息渲染建立来源边界测试规范，覆盖多块回复、Task 子代理、工具调用、推理部分、畸形 part 等场景。任何涉及 AI 引用/转录的改动，必须通过 provenance 边界断言。

## 预防措施

### 短期

- [ ] 为 `ReferencePicker` 增加交互测试，覆盖分类下钻 → 返回 → 继续输入的完整流程
- [ ] 审查 `electron/references/providers.ts` 中所有 `uiMessageText` 调用路径，替换为 `excerptBlockText` / `renderMessage` / `renderTranscript`
- [ ] 检查 `src/pages/Chat.tsx` 及相关弹层的 z-index 层级，确保所有 Radix popover 高于输入框
- [ ] 补充 `transcript.etest.ts` 中工具、子代理、畸形 part 的边界测试

### 长期

- [ ] 建立“结构化消息 → 文本渲染”规范：任何面向 AI 的转录必须按块渲染，保留来源标签，不得静默丢弃工具/子代理内容
- [ ] 在 CI 中强制执行引用渲染回归测试，覆盖 `@thread --full`、`@message`、记录包预览
- [ ] 建立前端 z-index 层级令牌和文档，避免输入框覆盖弹层的同类问题
- [ ] 对所有引用 provider 的输出进行 provenance 审计，确保摘录、标题、预览均引用单一来源块

## 相关文档

- `src/components/ChatComposer.tsx` - 引用选择器下钻/返回逻辑，`handleReferenceKindClear` 实现
- `src/components/references/ReferencePicker.tsx` - 选择器头部返回控件与 `onKindClear` prop
- `src/locales/en.json` - 返回按钮英文文案
- `src/locales/ja.json` - 返回按钮日文文案
- `src/locales/zh.json` - 返回按钮中文文案
- `electron/references/providers.ts` - thread/message/bundle provider 块级渲染改造
- `electron/references/transcript.ts` - 新增块级转录渲染模块
- `electron/references/transcript.etest.ts` - 新增转录来源边界回归测试
- `src/pages/Chat.tsx` - Focus 模式 composer z-index 层级修复