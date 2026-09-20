# Postmortem: 引用面板与编辑器界面修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-262 |
| **严重级别** | P2 - 一般（界面与交互缺陷） |
| **影响范围** | 所有使用引用面板、首页编辑器、文件预览、消息时间提示以及 iOS 移动端界面的用户 |
| **发生时间** | 2026-09-20 |
| **持续时间** | 约 16 秒（两个修复提交在同一分钟内连续合并） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故是一组界面与交互缺陷的汇总修复。问题来源为 Been 在 Discord 上反馈的四类体验问题，并额外覆盖了 iOS 端一处平台样式缺陷。主要表现如下：

1. **参考托盘意外关闭**：用户每次点击“Add to this message”后，参考托盘都会自动关闭，必须回到侧边栏重新打开。原因是插入后编辑器抢占了焦点，被模态对话框判定为 focus-outside，从而将托盘关闭。
2. **批量添加无法可靠完成**：参考托盘缺少过滤和多选能力；即便支持逐条添加，多条连续插入也会读取过期草稿，导致后一次插入覆盖前一次，用户只能看到最后一条引用。
3. **编辑器覆盖层文本错位**：首页 composer 的高亮覆盖层使用 `inline-block` 绘制徽章，其换行方式与底层原始文本域不一致，导致标记层与文本内容错位，长徽章场景下甚至绘制到工具栏上。
4. **Markdown 预览缺少 Quote 操作**：文件预览中，代码文件选择文本后可以 Quote，但渲染后的 `.md` 预览无法执行相同操作。
5. **消息时间 tooltip 偏移**：消息卡片中的发送时间 tooltip 锚点低于相邻按钮，视觉上不统一。
6. **iOS 端 composer 出现方形描边**：iOS 样式选择器错误地作用于父级方形容器，导致圆形 composer 卡片外出现一个矩形描边。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-20 13:44:34 | 修复 iOS 端 composer 方形描边问题 | `20296ed5` |
| 2026-09-20 13:44:50 | 修复参考托盘关闭、批量插入、覆盖层对齐、Markdown Quote 与时间 tooltip | `22fb3da8` |

## 根因分析

### 问题 1：插入后强制聚焦导致参考托盘关闭

**文件**: `src/components/ChatComposer.tsx`、`src/atoms/references.ts`

**问题**：`insertReferenceToken` 在插入引用后总是通过 `setTimeout` 将焦点强制移动到 composer 的 textarea。对于参考托盘这类模态对话框而言，焦点移动到外部元素会被其焦点管理逻辑识别为 focus-outside，进而自动关闭托盘。用户每插入一次引用都必须重新打开托盘，交互流程被反复打断。

```typescript
// 问题代码
setTimeout(() => {
    const node = internalTextareaRef.current;
    if (!node) return;
    node.focus();
    node.setSelectionRange(nextCaret, nextCaret);
}, 0);
```

**修复**：在 `PendingReferenceInsert` 契约中新增 `keepFocus` 选项，并在 `insertReferenceTokens` 中通过 `focus` 参数控制是否抢占焦点。当请求来自需要保持打开状态的表面（参考托盘）时，传入 `focus: !keepFocus`，避免焦点外部化导致模态关闭。

```typescript
// 修复代码
export interface PendingReferenceInsert {
    token: ComposerReferenceToken;
    /**
     * 在同一批次中随 token 一起落入的更多 token（参考托盘多选）。
     * 一个请求完成，而不是逐 token 请求。
     */
    extraTokens?: ComposerReferenceToken[];
    /**
     * 保留焦点，不将焦点移动到 composer。
     * 参考托盘插入时需要保持打开状态。
     */
    keepFocus?: boolean;
    nonce: number;
}

// ChatComposer 中
if (options?.focus !== false) {
    setTimeout(() => {
        const node = internalTextareaRef.current;
        if (!node) return;
        node.focus();
        node.setSelectionRange(nextCaret, nextCaret);
    }, 0);
}
```

### 问题 2：多条引用批量添加时的读取竞态

**文件**: `src/components/ChatComposer.tsx`、`src/atoms/references.ts`

**问题**：原插入逻辑仅支持一次插入单个 token，且每次调用都独立读取 `referenceTokensRef.current` 与 `inputRef.current`。如果参考托盘要批量添加多个引用，逐条调用插入函数时，后续调用读取到的仍是插入前的旧草稿，导致前一次插入被覆盖，用户最终只看到最后一条引用。

```typescript
// 问题代码
const insertReferenceToken = useCallback(
    (candidate: { uri: string; kind: ComposerReferenceToken['kind']; title: string }, options?: { replaceTrigger?: boolean }): string | null => {
        const currentTokens = referenceTokensRef.current;
        // 逐条处理，调用方无法批量传入
        if (candidate.kind === 'scratch' && !currentTokens.some(t => t.uri === candidate.uri)) {
            const inDraft = tokensInDraft(inputRef.current, currentTokens).filter(t => t.kind === 'scratch');
            if (inDraft.length >= SCRATCH_REFERENCE_LIMIT) {
                toast.error(t('references.scratch.limit'));
                return null;
            }
        }
        const label = allocateTokenLabel(candidate.title, candidate.uri, currentTokens);
        const nextTokens = currentTokens.some(t => t.uri === candidate.uri)
            ? currentTokens
            : [...currentTokens, { label, uri: candidate.uri, kind: candidate.kind }];
        // ...
    },
    [onInputChange, onReferenceTokensChange, t]
);
```

**修复**：新增 `insertReferenceTokens`，一次接收多个候选引用，并在单一函数内维护局部可变状态 `tokens`、`text`、`caret`，按顺序应用所有插入。`PendingReferenceInsert` 增加 `extraTokens` 字段，使参考托盘可以将多选结果作为一个批次交给 composer，避免连续异步请求覆盖。同时临时引用的上限计算也改为在批次内逐步累加，仅在超出配额时提示。

```typescript
// 修复代码
const insertReferenceTokens = useCallback(
    (
        candidates: ReadonlyArray<{ uri: string; kind: ComposerReferenceToken['kind']; title: string }>,
        options?: { replaceTrigger?: boolean; focus?: boolean }
    ): string[] => {
        if (candidates.length === 0) return [];
        let tokens = referenceTokensRef.current;
        const textarea = internalTextareaRef.current;
        let text = inputRef.current;
        let caret = textarea && document.activeElement === textarea ? textarea.selectionStart : text.length;
        let scratchInDraft = tokensInDraft(text, tokens).filter(t => t.kind === 'scratch').length;
        const labels: string[] = [];
        let overLimit = false;
        candidates.forEach((candidate, index) => {
            const known = tokens.some(t => t.uri === candidate.uri);
            if (candidate.kind === 'scratch' && !known) {
                if (scratchInDraft >= SCRATCH_REFERENCE_LIMIT) {
                    overLimit = true;
                    return;
                }
                scratchInDraft += 1;
            }
            const label = allocateTokenLabel(candidate.title, candidate.uri, tokens);
            if (!known) tokens = [...tokens, { label, uri: candidate.uri, kind: candidate.kind }];
            // 只有第一个插入会吞掉用户输入的 `@query`
            const step = insertReferenceShorthand(text, caret, label, index === 0 ? options : { replaceTrigger: false });
            text = step.text;
            caret = step.caret;
            labels.push(label);
        });
        if (overLimit) toast.error(t('references.scratch.limit'));
        if (labels.length === 0) return labels;
        const nextCaret = caret;
        onReferenceTokensChange?.(tokens);
        onInputChange(text);
        setRefPickerOpen(false);
        setRefSearchValue('');
        // ...
    },
    [onInputChange, onReferenceTokensChange, t]
);
```

### 问题 3：编辑器覆盖层徽章换行模型不一致

**文件**: `src/components/ai-elements/prompt-input.tsx`

**问题**：PromptInput 的高亮覆盖层通过 `inline-block` 绘制技能徽章和引用徽章。`inline-block` 元素是一个原子盒子，整体换行并按块级方式包裹自身文本；而底层 textarea 的原始文本会在任意空格处自然换行。两者换行位置不一致，导致覆盖层文本与真实 caret 位置偏差，长徽章场景下覆盖层甚至会绘制到工具栏区域。

```tsx
// 问题代码
<span
    key={i}
    className="inline-block align-baseline bg-primary/10 ring-1 ring-primary/25 rounded-[3px]"
    style={{ boxDecorationBreak: 'clone', WebkitBoxDecorationBreak: 'clone' as never }}
>
...
<span
    key={i}
    className="inline-block align-baseline bg-foreground/[0.06] ring-1 ring-foreground/15 rounded-[3px]"
    style={{ boxDecorationBreak: 'clone', WebkitBoxDecorationBreak: 'clone' as never }}
    data-reference-kind={part.token.kind}
>
```

**修复**：将覆盖层徽章从 `inline-block` 改为普通 `inline`，使其与底层原始文本共享完全相同的换行行为。保留 `box-decoration-break: clone`，确保每个行片段都拥有独立的圆角与 ring 样式。

```tsx
// 修复代码：inline，而非 inline-block
<span
    key={i}
    className="bg-primary/10 ring-1 ring-primary/25 rounded-[3px]"
    style={{ boxDecorationBreak: 'clone', WebkitBoxDecorationBreak: 'clone' as never }}
>
...
<span
    key={i}
    className="bg-foreground/[0.06] ring-1 ring-foreground/15 rounded-[3px]"
    style={{ boxDecorationBreak: 'clone', WebkitBoxDecorationBreak: 'clone' as never }}
    data-reference-kind={part.token.kind}
>
```

### 问题 4：消息时间 tooltip 与其相邻按钮的高度基准不一致

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：消息卡片底部发送时间的 `<time>` 元素作为纯行内文本渲染，没有与相邻 `size="icon"` 按钮一致的高度，导致其 tooltip 锚点比相邻按钮低几个像素，视觉上不对齐。

```tsx
// 问题代码
<time dateTime={sentAt.iso} className="shrink-0 cursor-default select-none px-1 text-[11px] tabular-nums">
    {sentAt.short}
</time>
```

**修复**：为 `<time>` 增加 `inline-flex h-7 items-center`，使其与相邻 `size-7` 按钮共享相同的盒子高度，tooltip 锚点对齐到同一边缘。

```tsx
// 修复代码
<time dateTime={sentAt.iso} className="inline-flex h-7 shrink-0 cursor-default select-none items-center px-1 text-[11px] tabular-nums">
    {sentAt.short}
</time>
```

### 问题 5：iOS 端 composer 方形描边

**文件**: `ios/src/ios.css`

**问题**：iOS 样式规则使用了 `body[data-platform='ios'] :has(> .composer-shared)`，该选择器最终作用在 `.composer-shared` 的父级方形包裹元素上。给这个父级绘制 `box-shadow` 或 `ring` 会在圆角 composer 卡片外部画出明显的矩形描边，破坏 UI。

```css
/* 问题代码 */
body[data-platform='ios'] :has(> .composer-shared) {
    background-color: var(--background) !important;
    box-shadow:
        0 0 0 1px color-mix(in srgb, var(--border) 60%, transparent),
        0 6px 24px rgba(0, 0, 0, 0.08) !important;
}
.dark body[data-platform='ios'] :has(> .composer-shared) {
    box-shadow:
        0 0 0 1px color-mix(in srgb, var(--border) 80%, transparent),
        0 6px 24px rgba(0, 0, 0, 0.35) !important;
}
```

**修复**：将样式目标精确指向 `.composer-shared form[data-slot='prompt-input']`，即实际圆角卡片本身，并移除 1px `ring`，仅保留柔和的环境阴影。

```css
/* 修复代码 */
body[data-platform='ios'] .composer-shared form[data-slot='prompt-input'] {
    background-color: var(--background) !important;
    box-shadow: 0 6px 24px rgba(0, 0, 0, 0.08) !important;
}
.dark body[data-platform='ios'] .composer-shared form[data-slot='prompt-input'] {
    box-shadow: 0 6px 24px rgba(0, 0, 0, 0.35) !important;
}
```

### 问题 6：Markdown 预览缺少 Quote 操作

**文件**: `src/components/artifacts/files/FilePreview.tsx`

**问题**：文件预览组件中，代码文件已经支持选择文本后弹出 Quote 操作，但渲染后的 Markdown 预览没有提供相同入口。用户在阅读 Markdown 文档时无法像代码文件一样引用选中内容。

**修复**：本次提交为渲染后的 `.md` 预览添加了 Quote 操作，其 `L-range` 定位基于源文件行号，且对 Markdown 标记不敏感；同时修复了弹出层在窄窗格内可能超出边界的问题。由于提交 diff 未完整展示该文件代码，此处仅记录行为变更。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `20296ed5` | 修复 iOS 端 composer 卡片外出现方形描边的问题 |
| `22fb3da8` | 修复参考托盘插入后关闭、增加过滤与多选、修复批量插入竞态、修复首页编辑器覆盖层对齐、Markdown 预览 Quote 能力以及消息时间 tooltip 对齐 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **交互中断** | 高 | 在参考托盘中每次添加引用后托盘自动关闭，用户必须重新打开 |
| **数据完整性** | 中 | 批量添加引用时，后一次添加会覆盖前一次，导致引用丢失 |
| **视觉错位** | 中 | 首页编辑器覆盖层文本与底层 textarea 换行不一致，高亮层偏移 |
| **功能缺失** | 中 | Markdown 文件预览无法像代码文件一样 Quote 选中文本 |
| **视觉不一致** | 低 | 消息时间 tooltip 锚点低于相邻按钮 |
| **移动端视觉缺陷** | 低 | iOS 端 composer 卡片外出现矩形描边 |

## 经验教训

### 1. 焦点管理必须与弹出层/模态对话框协调

无条件将焦点移动到 composer 会干扰参考托盘等模态表面的焦点管理，导致托盘在用户操作时意外关闭。插入动作应该接受 `keepFocus` 或 `focus` 选项，由调用方决定焦点归属。

**行动项**: 审计所有通过 `setTimeout` 强制 `focus()` 的路径，确认在弹出层、模态对话框场景下是否需要保留焦点。

### 2. 批量操作必须作为单次事务处理

逐条调用插入引用时，由于每次都通过 ref 读取草稿，连续请求会读到插入前的旧状态并互相覆盖。对于批量操作，应该在单个回调内一次接收所有候选，并在局部变量中连续更新 `tokens`、`text` 和 `caret`。

**行动项**: 审查所有通过 ref 读取草稿的写入路径，确保批量操作具备原子性；禁止在一次用户操作中多次触发独立状态更新。

### 3. 覆盖层必须与底层文本共享换行模型

`inline-block` 元素拥有与底层 textarea 不同的换行行为，导致高亮层与原始文本换行位置不一致。覆盖层徽章应使用 `inline`，并配合 `box-decoration-break: clone` 实现跨行样式。

**行动项**: 在 PromptInput 覆盖层组件中增加注释和视觉回归测试，防止后续改回 `inline-block`。

### 4. 平台特定样式选择器要精确匹配目标节点

使用 `:has(> .composer-shared)` 这类宽泛的选择器会把样式作用到父级方形容器，导致圆角卡片外部出现方形描边。平台样式应直接定位到实际渲染目标，例如使用组件内部的 `data-slot` 属性。

**行动项**: 为 iOS / 平台 CSS 建立视觉回归测试，并制定选择器使用规范，优先使用 `data-slot` 或组件内部稳定标识。

## 预防措施

### 短期

- [ ] 为参考托盘新增 E2E 测试：验证点击“Add to this message”后托盘保持打开。
- [ ] 为批量插入新增单元测试：验证多个引用 token 在一次操作中全部写入草稿，不发生覆盖。
- [ ] 为 PromptInput 覆盖层新增视觉回归截图，覆盖长徽章换行场景。
- [ ] 为 iOS composer 圆角卡片新增平台样式回归检查。

### 长期

- [ ] 抽象 composer 焦点管理策略，统一支持 `focus` / `keepFocus` 选项，避免各调用方自行处理焦点。
- [ ] 推广原子性批量插入模式到其他面板（如附件、链接、索引），避免连续写入竞态。
- [ ] 建立平台样式规范：平台 CSS 必须使用组件内部选择器，禁止使用宽泛的祖先 `:has()` 选择器。
- [ ] 统一文件预览的文本选中交互：代码文件与 Markdown 预览应共享相同的 Quote 逻辑与 L-range 定位。

## 相关文档

- `src/atoms/references.ts` - `PendingReferenceInsert` 契约扩展：`extraTokens`、`keepFocus`。
- `src/components/ChatComposer.tsx` - 编辑器插入引用逻辑，批量插入与焦点控制。
- `src/components/ChatMessageCard.tsx` - 消息卡片时间 tooltip 高度对齐。
- `src/components/ai-elements/prompt-input.tsx` - 合成输入框覆盖层徽章换行模型修复。
- `src/components/artifacts/files/FilePreview.tsx` - 文件预览 Markdown Quote 能力。
- `src/components/references/ScratchReferencesEntry.tsx` - 参考托盘过滤与多选界面。
- `src/locales/en.json` / `src/locales/ja.json` / `src/locales/zh.json` - 新增 UI 文案。
- `ios/src/ios.css` - iOS 平台 composer 卡片样式修复。