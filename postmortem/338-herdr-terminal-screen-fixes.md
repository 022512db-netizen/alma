# Postmortem: herdr 终端屏幕条纹与视图跟随修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-338 |
| **严重级别** | P2 - 中等 (用户界面与交互缺陷) |
| **影响范围** | 所有使用 herdr 终端视图的用户；特别是分数缩放显示器用户、带背景色终端屏幕用户，以及使用 Codex / Claude Code `/resume` 选择器的用户 |
| **发生时间** | 2026-11-06 16:45 – 2026-11-06 16:54（提交时间） |
| **持续时间** | 约 9 分钟（两次修复提交间隔） |
| **修复 Commits** | 2 个 |

## 事故描述

herdr 终端视图存在两组独立的用户可见问题：

1. **行间条纹问题**：当终端屏幕包含背景色时，在部分显示环境（如 KDE Wayland 125% 分数缩放）下，行与行之间会出现明显的水平条纹。原因是行高按 CSS 的 `1.25` 倍行距计算后，落在设备像素的半个像素上；同时背景色以 `inline` 方式绘制，只覆盖字体内容区域，无法铺满整行高度。该问题由 Discord 用户 xunflash 报告。

2. **视图跟随问题**：herdr 的 terminal view 会镜像一个可能比实际视图更高的 pane，并且始终固定在底部。当 Codex 或 Claude Code 的 `/resume` picker 打开时，它的标题和列表在上方，底部只有按键提示，用户看到的只是空白行下方的按键提示，无法看到 picker 的主要内容；在长列表中，方向键移动选择项时，视图也不会跟随选中项滚动，用户只能通过滚轮手动寻找。该问题由 Discord 用户 leslie_luo 和 oreoft 报告。

该事故属于用户界面与交互缺陷，未造成数据泄漏或系统崩溃，但显著影响终端在特定环境下的可读性与键盘操作体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-06 16:45 | 修复终端视图跟随按键变化：`/resume` picker 正确显示，方向键移动时视图跟随选中项 | `cfaa0def` |
| 2026-11-06 16:54 | 修复带背景终端屏幕的行间条纹，并改进单元格宽度测量 | `36779397` |

## 根因分析

### 问题 1: 行高未对齐到设备像素，背景只覆盖内联内容区域，导致行间条纹

**文件**: `src/components/herdr/ScreenView.tsx`、`src/lib/herdr/rowPitch.ts`

**问题**：终端行容器使用 Tailwind 的 `leading-[1.25]`，行距为 `fontSize * 1.25` CSS 像素。在 125% 分数缩放下，例如 `13px * 1.25 = 16.25px`，换算到设备像素为 `20.3125` 设备像素，每行的边缘都落在半个设备像素上。同时，`span` 的背景以 `inline` 方式绘制，只覆盖字体内容区域而不是整个行盒，导致背景行之间出现未被背景覆盖的缝隙，表现为行间条纹。

```typescript
// 问题代码
// TerminalRow 渲染
<div className="min-h-[1.25em]">
  ...
  <span
    key={k}
    style={{
      color: c.color,
      background: c.background,
      opacity: c.opacity,
      ...
    }}
  >
```

```typescript
// 问题代码
// TerminalText 容器
<div
  data-terminal-text
  className={cn('select-text whitespace-pre leading-[1.25]', className)}
  style={{ fontSize: fontSize ?? face.fontSize, fontFamily: fontFamily ?? face.fontFamily, fontVariantLigatures: 'none' }}
>
```

**修复**：新增 `rowPitch` 工具函数，将行距按设备像素取整：

```typescript
// 修复代码 - src/lib/herdr/rowPitch.ts
export const LINE_HEIGHT = 1.25;

/** The row pitch in CSS px for a font size: LINE_HEIGHT of it, rounded to whole device pixels. */
export function rowPitch(fontSize: number, dpr: number): number {
    const scale = Number.isFinite(dpr) && dpr > 0 ? dpr : 1;
    return Math.max(1, Math.round(fontSize * LINE_HEIGHT * scale)) / scale;
}

/** The display's device pixels per CSS px, and a call whenever it changes (a move to another screen, a zoom). */
export function watchDevicePixelRatio(onChange: (dpr: number) => void): () => void {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return () => {};
    let query: MediaQueryList | null = null;
    const listen = () => {
        query?.removeEventListener('change', changed);
        query = window.matchMedia(`(resolution: ${window.devicePixelRatio || 1}dppx)`);
        query.addEventListener('change', changed);
    };
    const changed = () => {
        listen();
        onChange(window.devicePixelRatio || 1);
    };
    listen();
    return () => query?.removeEventListener('change', changed);
}
```

在 `ScreenView` 中，行容器改为固定 `height: pitch`，并将带背景的 `span` 改为 `inline-block` 盒子，铺满整行高度：

```typescript
// 修复代码 - TerminalRow
const box = { display: 'inline-block', height: pitch, verticalAlign: 'top' } as const;

<div style={{ height: pitch }}>
  ...
  <span
    key={k}
    style={{
      ...(c.background ? box : null),
      color: c.color,
      background: c.background,
      opacity: c.opacity,
      ...
    }}
  >
```

```typescript
// 修复代码 - TerminalText 容器
<div
  data-terminal-text
  className={cn('select-text whitespace-pre', className)}
  style={{ fontSize: size, lineHeight: `${pitch}px`, fontFamily: fontFamily ?? face.fontFamily, fontVariantLigatures: 'none' }}
>
```

同时新增 `useDevicePixelRatio` hook，监听窗口在不同屏幕间移动或浏览器缩放时 DPR 的变化。

---

### 问题 2: 单元格宽度只在挂载时测量一次，终端字体异步加载后 Fit 模式未重新计算

**文件**: `src/components/herdr/ScreenView.tsx`

**问题**：终端字体是异步加载的。在 `useLayoutEffect` 中，`cell` 宽度仅根据当时的 probe 元素计算一次：

```typescript
// 问题代码
useLayoutEffect(() => {
    const w = probe.current?.getBoundingClientRect().width;
    if (w) setCell(w / 10 / fontSize);
}, [fontSize, face.fontFamily]);
```

如果终端字体在视图打开后才完成加载，probe 元素的宽度会发生变化，但组件没有重新测量，导致 `cell` 值仍基于 fallback 字体宽度。结果是 Fit 模式无法正确填满视图，用户必须手动 resize 窗口才能恢复。

**修复**：在 `useLayoutEffect` 中使用 `ResizeObserver` 监听 probe 元素的宽度变化，只要宽度改变就重新计算 `cell`：

```typescript
// 修复代码
useLayoutEffect(() => {
    const el = probe.current;
    if (!el) return;
    const measure = () => {
        const w = el.getBoundingClientRect().width;
        if (w) setCell(w / 10 / fontSize);
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
}, [fontSize, face.fontFamily]);
```

---

### 问题 3: 终端视图始终固定在底部，未跟随按键引起的内容变化

**文件**: `src/components/herdr/ScreenView.tsx`、`src/lib/herdr/screenFollow.ts`

**问题**：原始滚动逻辑在 `pinned` 状态下总是滚动到底部：

```typescript
// 问题代码
useLayoutEffect(() => {
    const el = scroller.current;
    if (!el) return;
    if (keepFromBottom.current !== null) {
        el.scrollTop = el.scrollHeight - keepFromBottom.current;
        keepFromBottom.current = null;
    } else if (pinned.current) el.scrollTop = el.scrollHeight;
    lastScroll.current = { top: el.scrollTop, height: el.scrollHeight };
}, [raw, shownSize]);
```

发送按键时也没有记录最后输入时间：

```typescript
// 问题代码
const send = (next: TerminalInput) => {
    setHistory(null);
    pinned.current = true;
    const last = queue.current.at(-1);
    ...
};
```

这种“固定到底部”的策略适用于流式输出，却不适用于全屏 picker 等交互界面。`/resume` picker 的标题和列表在上方，底部只有按键提示；固定底部导致用户只能看到底部提示，而看不到可选项。同样，当方向键移动选择项时，变化发生在上方某一行，视图不会滚动到该行。

**修复**：新增 `screenFollow.ts`，通过比较前后帧行内容找出变化行，并计算需要滚动到的位置：

```typescript
// 修复代码 - src/lib/herdr/screenFollow.ts
/** How long after a key press a redraw counts as its answer. */
export const FOLLOW_INPUT_MS = 1500;

/** The first and last rows that differ between two frames, or null when none do. */
export function changedRows(prev: readonly string[], next: readonly string[]): [number, number] | null {
    let first = -1;
    let last = -1;
    const n = Math.max(prev.length, next.length);
    for (let i = 0; i < n; i++) {
        if (prev[i] !== next[i]) {
            if (first < 0) first = i;
            last = i;
        }
    }
    return first < 0 ? null : [first, last];
}

/**
 * The scrollTop that brings `top`..`bottom` (px in the content) into a view
 * `height` tall now scrolled to `scrollTop`, moving as little as it can; its
 * top when it is taller than the view. Null when it is in view already.
 */
export function scrollToShow(top: number, bottom: number, scrollTop: number, height: number, margin = 0): number | null {
    if (top >= scrollTop && bottom <= scrollTop + height) return null;
    if (bottom - top + 2 * margin > height || top < scrollTop) return Math.max(0, top - margin);
    return Math.max(0, bottom - height + margin);
}
```

在 `ScreenView` 中，新增 `lastInput` 和 `drawnRows` 引用，并在 redraw 时优先调用 `followAnswer`：

```typescript
// 修复代码 - ScreenView useLayoutEffect
const lastInput = useRef(0);
const drawnRows = useRef<string[]>([]);

useLayoutEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const rows = raw ? raw.split('\n') : [];
    const before = drawnRows.current;
    drawnRows.current = rows;
    if (keepFromBottom.current !== null) {
        el.scrollTop = el.scrollHeight - keepFromBottom.current;
        keepFromBottom.current = null;
    } else if (history === null && Date.now() - lastInput.current < FOLLOW_INPUT_MS && followAnswer(el, before, rows, line)) {
        pinned.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
    } else if (pinned.current) el.scrollTop = el.scrollHeight;
    lastScroll.current = { top: el.scrollTop, height: el.scrollHeight };
}, [raw, line]);
```

发送按键时记录最后输入时间：

```typescript
// 修复代码 - ScreenView send
const send = (next: TerminalInput) => {
    setHistory(null);
    pinned.current = true;
    lastInput.current = Date.now();
    const last = queue.current.at(-1);
    ...
};
```

`followAnswer` 优先跟随光标所在行；如果应用隐藏了光标，则跟随变化行。若变化内容高度超过视图高度，则滚动到其顶部：

```typescript
// 修复代码 - followAnswer
function followAnswer(el: HTMLElement, before: string[], rows: string[], line: number): boolean {
    const text = el.querySelector('[data-terminal-text]');
    if (!text) return false;
    let first: Element | null = null;
    let last: Element | null = null;
    const cursor = text.querySelector('[data-terminal-cursor]');
    if (cursor) first = last = cursor.parentElement;
    else {
        const changed = changedRows(before, rows);
        if (!changed) return false;
        first = text.children[changed[0]] ?? null;
        last = text.children[Math.min(changed[1], text.children.length - 1)] ?? null;
    }
    if (!first || !last) return false;
    const origin = el.getBoundingClientRect().top - el.scrollTop;
    const top = first.getBoundingClientRect().top - origin;
    const bottom = last.getBoundingClientRect().bottom - origin;
    const to = scrollToShow(top, bottom, el.scrollTop, el.clientHeight, line);
    if (to !== null) el.scrollTop = to;
    return true;
}
```

---

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `36779397` | 修复带背景终端屏幕的行间条纹：行距按设备像素取整，背景铺满整行，并使用 `ResizeObserver` 在终端字体加载后重新测量单元格宽度 |
| `cfaa0def` | 修复终端视图跟随按键变化：`/resume` picker 从顶部显示，方向键移动选择时视图跟随光标或变更行滚动 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉缺陷** | 中 | 带背景终端屏幕在分数缩放下出现行间条纹，影响可读性 |
| **交互障碍** | 中 | `/resume` picker 打开时只显示底部按键提示，用户看不到可恢复会话列表 |
| **键盘导航失效** | 中 | 长列表中方向键移动选择项时视图不跟随，用户无法看到当前选中项 |
| **Fit 模式失效** | 低 | 终端字体加载后 Fit 模式未重新计算单元格宽度，必须手动 resize 才能填满视图 |
| **跨屏缩放稳定性** | 低 | 窗口在不同 DPR 屏幕间移动时，行距不会自动适配新的缩放环境 |

## 经验教训

### 1. 分数缩放环境下的像素对齐不可忽视

在高 DPI 和分数缩放（如 125%、150%）环境中，任何固定像素尺寸都可能落在半个设备像素上，导致边缘模糊或缝隙。终端渲染中行距、边框、背景等均需要按设备像素取整。

**行动项**: 审查所有使用固定 `line-height`、`height`、`border` 的 UI 组件，确保在分数缩放下对齐到设备像素；建立通用的像素对齐工具函数。

### 2. 视图滚动策略应基于“内容变化”，而非固定底部

“始终固定底部”只适合流式输出，不适合 picker、编辑器等交互式全屏界面。终端视图应根据最近一次按键引发的变化行或光标位置来决定滚动目标。

**行动项**: 将 `changedRows` 和 `scrollToShow` 推广为终端视图的通用滚动跟随工具，并在其他需要键盘导航的视图中复用。

### 3. 一次性布局测量需监听异步资源加载完成

在字体、图片等异步资源加载完成前进行一次性测量，会得到不准确的布局数据。应使用 `ResizeObserver` 监听元素尺寸变化，或在字体加载完成后重新测量。

**行动项**: 排查 `useLayoutEffect` 中所有一次性 `getBoundingClientRect` 测量，评估是否需要 `ResizeObserver` 或 `document.fonts.ready` 防护。

### 4. 用户报告的真实场景应固化为回归测试

本次两个问题均由真实用户在不同显示环境和操作模式下发现。修复后新增了 `rowPitch.test.ts`、`screenFollow.test.ts` 以及组件级测试，覆盖了分数缩放、picker 打开和方向键导航场景。

**行动项**: 继续为终端渲染补充多 DPR 场景测试和交互级回归测试，防止在后续重构中退化。

## 预防措施

### 短期

- [ ] 增加终端渲染在 100%、125%、150% 等 DPR 下的视觉回归测试
- [ ] 审查所有终端行高、背景绘制逻辑，移除未对齐到设备像素的固定尺寸
- [ ] 为 `/resume` picker 和方向键导航增加端到端测试
- [ ] 审计 `useLayoutEffect` 中一次性布局测量，改用 `ResizeObserver` 或字体加载完成回调

### 长期

- [ ] 将终端布局指标（行距、单元格宽度、DPR）抽象为统一的响应式布局模块
- [ ] 建立跨屏 DPR 变化和浏览器缩放场景的测试环境
- [ ] 将“根据变化行滚动”的策略推广到所有终端视图和虚拟化列表
- [ ] 在终端字体加载状态中集成 `document.fonts.ready`，确保首次布局即为最终字体

## 相关文档

- `src/components/herdr/ScreenView.tsx` - 主视图组件，包含行渲染、单元格测量、滚动跟随逻辑
- `src/components/herdr/ScreenView.test.tsx` - 组件级回归测试，覆盖条纹、Fit 模式、picker 和方向键导航
- `src/lib/herdr/rowPitch.ts` - 行距与 DPR 工具函数
- `src/lib/herdr/rowPitch.test.ts` - 行距单元测试，覆盖多种 DPR 与字号
- `src/lib/herdr/screenFollow.ts` - 变化行检测与滚动位置计算
- `src/lib/herdr/screenFollow.test.ts` - 滚动跟随单元测试