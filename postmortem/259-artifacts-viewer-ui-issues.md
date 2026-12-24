# Postmortem: 工件查看器界面问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-259 |
| **严重级别** | P3 - 一般（界面可用性问题） |
| **影响范围** | 使用工件查看器的用户，尤其是 Windows 平台用户；涉及文件预览头部、浏览器标签条、Artifact 标签条和 Changes 差异视图 |
| **发生时间** | 2026-09-19 |
| **持续时间** | 约 2 小时 35 分钟（从首个修复提交到最终修复提交） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两类独立的工件查看器界面问题：

1. **文件头部控件换行**：在文件预览头部中，原本设计为只有文件路径可以收缩和截断。但在窄容器或 CJK 文本场景下，“预览/代码”切换控件、编辑按钮、外部文件标记等控件也会被压缩甚至折行。由于 CJK 字符可以在任意两个字符间断行，导致“预览”、“代码”、“编辑”等标签从单行变成双行，破坏头部布局。

2. **标签条滚动条错乱**：浏览器标签条和 Artifact 标签条使用了 `scrollbar-none`、`scrollbar-hide` 等 CSS 工具类，但对应样式并未在样式表中定义。macOS 的覆盖式滚动条会掩盖这个问题；在 Windows 上，基础 `::-webkit-scrollbar` 样式会给滚动条绘制经典的 8px 轨道，导致标签条在固定高度内出现水平滚动条，并通过 `overflow-y` 计算为 `auto` 进一步长出垂直滚动条。

3. **Changes 差异代码无语法高亮**：Changes 标签页中，编辑（edit）和重写（rewrite）行的 diff 正文以单色纯文本渲染，只有行背景色提示新增或删除；而相邻的完整 Write 行则有语法高亮。这导致代码变更内容不够直观，阅读体验不一致。

该事故为纯前端界面问题，不涉及数据泄漏或安全风险。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-19 15:32 | 修复 Changes diff 代码未进行语法高亮的问题 | `89cc5228` |
| 2026-09-19 18:07 | 修复文件头部控件保持单行，以及浏览器标签条不再出现滚动条的问题 | `40177409` |

## 根因分析

### 问题 1：未定义的滚动条工具类导致 Windows 经典滚动条泄漏

**文件**: `src/index.css`、`src/components/artifacts/preview/PreviewContainer.tsx`、`src/components/artifacts/ArtifactTabs.tsx`

**问题**：

标签条组件使用了 `scrollbar-none` 和 `scrollbar-hide` 类名，但全局样式表中并没有定义这些工具类。macOS 的覆盖式滚动条会隐藏滚动条，因此问题未在开发环境中暴露。Windows 的基础 `::-webkit-scrollbar` 样式会给滚动条绘制 8px 经典轨道，导致标签条在固定高度内出现水平滚动条。由于 `overflow-x-auto` 会使 `overflow-y` 的计算值变为 `auto`，水平滚动条进一步占用固定高度，触发垂直溢出，生成第二条垂直滚动条。

```tsx
// 问题代码 - ArtifactTabs.tsx
<div className="flex items-center gap-0.5 px-2 py-1 border-b border-border/50 overflow-x-auto scrollbar-hide">
```

```tsx
// 问题代码 - PreviewContainer.tsx
<div className="flex items-center gap-0.5 px-1.5 h-8 border-b border-border bg-muted/20 overflow-x-auto scrollbar-none">
```

```css
/* 问题：全局样式表中不存在 .scrollbar-none 或 .scrollbar-hide */
```

**修复**：

在 `src/index.css` 中新增 `scrollbar-none` 工具类定义，隐藏滚动条并移除 `::-webkit-scrollbar` 显示。同时显式设置 `overflow-y-hidden`，并为浏览器标签条补充鼠标滚轮横向滚动映射。

```css
/* 修复代码 - index.css */
.scrollbar-none {
    scrollbar-width: none;
}

.scrollbar-none::-webkit-scrollbar {
    display: none;
}
```

```tsx
// 修复代码 - ArtifactTabs.tsx
<div className="flex items-center gap-0.5 px-2 py-1 border-b border-border/50 overflow-x-auto scrollbar-none">
```

```tsx
// 修复代码 - PreviewContainer.tsx
<div
    className="flex items-center gap-0.5 px-1.5 h-8 border-b border-border bg-muted/20 overflow-x-auto overflow-y-hidden scrollbar-none"
    onWheel={e => {
        if (e.deltaX !== 0 || e.deltaY === 0) return;
        const strip = e.currentTarget;
        if (strip.scrollWidth <= strip.clientWidth) return;
        strip.scrollLeft += e.deltaY;
    }}
>
```

### 问题 2：文件预览头部非路径控件缺少收缩和换行约束

**文件**: `src/components/artifacts/files/FilePreview.tsx`

**问题**：

文件预览头部的布局策略是：文件路径使用 `flex-1 truncate` 优先收缩并截断。但其他控件没有明确禁止收缩和换行。CJK 文本可以在任意两个字符之间断行，因此在窄容器中，“预览”、“代码”、“编辑”等标签会被压缩成两行。150px 宽度下复现结果为：旧的“预览”尺寸为 40×29 两行；修复后为 46×16 单行。

```tsx
// 问题代码 - streaming 状态指示
<span className="flex items-center gap-1 text-[10px] text-primary">
```

```tsx
// 问题代码 - 外部文件标记
<span className="flex shrink-0 items-center gap-1 rounded-full border border-border/60 px-1.5 py-0.5 text-[10px] text-muted-foreground">
```

```tsx
// 问题代码 - Markdown 预览切换
<div className="flex items-center border border-border rounded-md overflow-hidden">
```

```tsx
// 问题代码 - 编辑/保存控件
<div className="flex items-center gap-1">
```

```tsx
// 问题代码 - 编辑按钮
<button
    className="flex items-center gap-1 rounded-md border border-border px-2 py-0.5 text-xs text-muted-foreground transition-colors hover:bg-muted/50 hover:text-foreground"
>
```

**修复**：

为除路径之外的所有头部控件增加 `shrink-0 whitespace-nowrap`，确保它们不收缩、不折行。只有文件路径保持可收缩和截断。

```tsx
// 修复代码 - streaming 状态指示
<span className="flex shrink-0 items-center gap-1 whitespace-nowrap text-[10px] text-primary">
```

```tsx
// 修复代码 - 外部文件标记
<span className="flex shrink-0 items-center gap-1 whitespace-nowrap rounded-full border border-border/60 px-1.5 py-0.5 text-[10px] text-muted-foreground">
```

```tsx
// 修复代码 - Markdown 预览切换
<div className="flex shrink-0 items-center whitespace-nowrap border border-border rounded-md overflow-hidden">
```

```tsx
// 修复代码 - 编辑/保存控件
<div className="flex shrink-0 items-center gap-1 whitespace-nowrap">
```

```tsx
// 修复代码 - 编辑按钮
<button
    className="flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md border border-border px-2 py-0.5 text-xs text-muted-foreground transition-colors hover:bg-muted/50 hover:text-foreground"
>
```

### 问题 3：Changes diff 缺少行级语法高亮映射

**文件**: `src/components/artifacts/git/WorkspaceDiffViewer.tsx`、`src/lib/shikiHighlighter.ts`

**问题**：

Changes 标签页中的编辑和重写行会计算并渲染 diff，但 `DiffLine` 只接收纯文本行和变更类型，没有进行语法高亮。`computeLineDiff` 仅返回 `line` 和 `type`，丢失了每行来自旧版本或新版本的哪一侧、原始行索引等信息，因此即使有行级高亮 API 也无法映射回原始着色结果。最终 diff 正文显示为单色文本。

```typescript
// 问题代码 - computeLineDiff 行类型
const lines: Array<{ line: string; type: 'added' | 'removed' | 'unchanged' }> = [];

// 问题代码 - 只存储变更类型
lines.push({ line, type: 'added' });
```

```tsx
// 问题代码 - DiffLine 只渲染纯文本
<span className={cn('flex-1 whitespace-pre-wrap break-all pr-3', textClass)}>{line || ' '}</span>
```

**修复**：

新增 `highlightLines` API，返回每个源代码行对应的 shiki HTML 片段。`computeLineDiff` 为每个 diff 行增加 `source` 和 `index` 来源信息，`useDiffHighlight` 在 diff 展开后异步高亮旧/新两侧代码，`DiffLine` 在拿到 HTML 时用 `dangerouslySetInnerHTML` 渲染，保持 token 颜色，同时行背景色仍表示新增/删除。shiki 尚未返回或解析失败时回退为纯文本。

```typescript
// 修复代码 - 行来源信息
type DiffLineType = 'added' | 'removed' | 'unchanged';

interface DiffHighlight {
    old: string[];
    new: string[];
}

const lines: Array<{ line: string; type: DiffLineType; source: 'old' | 'new'; index: number }> = [];
let oldIndex = 0;
let newIndex = 0;

if (change.added) {
    lines.push({ line, type: 'added', source: 'new', index: newIndex++ });
    addedLines++;
} else if (change.removed) {
    lines.push({ line, type: 'removed', source: 'old', index: oldIndex++ });
    removedLines++;
} else {
    lines.push({ line, type: 'unchanged', source: 'new', index: newIndex++ });
    oldIndex++;
}
```

```tsx
// 修复代码 - DiffLine 支持 HTML 高亮
{html !== undefined ? (
    <span className="flex-1 whitespace-pre-wrap break-all pr-3" dangerouslySetInnerHTML={{ __html: html || ' ' }} />
) : (
    <span className={cn('flex-1 whitespace-pre-wrap break-all pr-3', textClass)}>{line || ' '}</span>
)}
```

```typescript
// 修复代码 - shikiHighlighter.ts 新增行级高亮 API
export async function highlightLines(code: string, lang: string, isDark: boolean): Promise<string[]> {
    const theme = isDark ? currentDarkTheme : currentLightTheme;
    const highlighter = await getHighlighter();

    let langToUse = lang;
    if (!highlighter.getLoadedLanguages().includes(lang as BundledLanguage)) {
        try {
            await highlighter.loadLanguage(lang as BundledLanguage);
        } catch {
            langToUse = 'plaintext';
        }
    }

    let themeToUse = theme;
    if (!highlighter.getLoadedThemes().includes(theme as BundledTheme)) {
        themeToUse = theme.includes('light') ? 'one-light' : 'one-dark-pro';
    }

    const { tokens } = highlighter.codeToTokens(code, {
        lang: langToUse as BundledLanguage,
        theme: themeToUse as BundledTheme,
    });
    return tokens.map(line =>
        line.map(token => (token.color ? `<span style="color:${token.color}">${escapeHtml(token.content)}</span>` : escapeHtml(token.content))).join('')
    );
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `40177409` | fix(artifacts): the file header's controls stay on one line, the browser tab strip never grows a scrollbar |
| `89cc5228` | fix(artifacts): the Changes diff colors its code |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **标签条滚动条错乱** | 中 | Windows 用户会在浏览器标签条和 Artifact 标签条上看到 8px 经典水平滚动条，并进一步出现垂直滚动条，占用固定高度，视觉杂乱 |
| **文件头部控件换行** | 中 | 窄容器或 CJK 文本下，“预览/代码”切换、编辑按钮等控件从单行折成两行，破坏头部布局 |
| **标签条横向滚动不便** | 低 | 滚动条被隐藏后，鼠标用户无法直接通过滚动条横向滚动多个标签 |
| **Changes diff 无语法高亮** | 中 | 编辑和重写行的代码变更以单色文本显示，与完整 Write 行的高亮效果不一致，降低差异可读性 |
| **数据/安全问题** | 无 | 纯前端 UI 问题，不涉及数据泄漏或安全风险 |

## 经验教训

### 1. 使用自定义 CSS 工具类前必须确保其已被定义

代码中使用了 `scrollbar-none` 和 `scrollbar-hide`，但样式表中并未定义它们。macOS 的覆盖式滚动条掩盖了问题，Windows 的基础滚动条样式则直接暴露了缺陷。类似问题不能依赖平台差异来“自动隐藏”。

**行动项**: 增加对未定义 Tailwind/自定义工具类的静态检查，全面搜索 `scrollbar-*` 类名，确保所有使用的工具类都有对应 CSS 定义。

### 2. Flex 容器中 CJK 文本必须显式控制收缩和折行

CJK 文本可以在任意两个字符之间换行，这导致原本应该保持单行的控件在空间不足时站成两行。在头部或工具条布局中，应当明确指定唯一允许收缩/截断的元素，其余控件必须设置为 `shrink-0 whitespace-nowrap`。

**行动项**: 审计所有文件头部、工具条和密集布局中的 flex 子项，形成“唯一可收缩元素”模式，并通过代码评审或 lint 规则固化。

### 3. 行级 diff 渲染必须保留行来源信息以支持语法高亮

`computeLineDiff` 最初只保留行文本和变更类型，无法将 diff 行映射回原始代码行，导致无法复用 shiki 高亮结果。后来通过给每行补充 `source` 和 `index` 来源信息，才能实现“整体高亮、按行查表”的渲染方式。

**行动项**: 在所有需要行级 diff 或 gutter 渲染的位置复用 `highlightLines`，并确保 diff 算法保留行来源和索引。

## 预防措施

### 短期

- [ ] 搜索并替换所有未定义的 `scrollbar-hide`、`scrollbar-none` 等工具类，确保全局样式表中有对应定义
- [ ] 为 FilePreview 头部在 150px、200px 等窄宽度下添加视觉回归测试，验证“预览/代码”和“编辑”按钮始终单行
- [ ] 在 Windows 经典滚动条样式下为 PreviewContainer 和 ArtifactTabs 添加 Playwright 测试，验证无水平/垂直滚动条
- [ ] 为 Changes diff 添加测试：编辑/重写行展开后应包含 shiki 生成的彩色 token，无法高亮时回退为纯文本
- [ ] 审计所有使用 `overflow-x-auto` 的固定高度容器，确认是否需要显式 `overflow-y-hidden`

### 长期

- [ ] 建立集中式滚动条工具类规范，并构建 macOS overlay / Windows classic 跨平台滚动条视觉回归测试矩阵
- [ ] 抽取共享的 DiffLine / DiffViewer 组件，内置异步语法高亮、行来源映射和 fallback 逻辑，避免不同位置重复实现
- [ ] 制定 flex 密集工具条 UI 规范：明确一个可收缩/截断元素，其余控件统一 `shrink-0 whitespace-nowrap`
- [ ] 对 CJK 文本在窄布局和 UI 字体缩放场景下增加自动化截图测试，避免类似换行问题回归

## 相关文档

- `src/components/artifacts/preview/PreviewContainer.tsx` - 浏览器标签条滚动行为与滚轮横向滚动修复
- `src/components/artifacts/ArtifactTabs.tsx` - Artifact 标签条滚动条工具类修复
- `src/components/artifacts/files/FilePreview.tsx` - 文件头部控件收缩/换行修复
- `src/index.css` - 新增 `scrollbar-none` 工具类定义
- `src/components/artifacts/git/WorkspaceDiffViewer.tsx` - Changes diff 语法高亮与行来源映射
- `src/lib/shikiHighlighter.ts` - 新增行级语法高亮 `highlightLines` API