# Postmortem: 截图编辑器工具栏与标注颜色选择改进

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-198 |
| **严重级别** | P2 - 中等（用户体验、功能可用性与视觉一致性问题） |
| **影响范围** | 所有使用截图编辑器（`WindowCaptureDialog`）进行窗口捕获、标注、纯色遮盖、缩放和平移操作的用户 |
| **发生时间** | 2026-08-20 16:58:45 ~ 2026-08-20 17:21:29 |
| **持续时间** | 约 23 分钟（集中修复窗口） |
| **修复 Commits** | 3 个 |

## 事故描述

用户在使用截图编辑器进行图像标注时遇到多个关联的体验缺陷：

1. **纯色遮盖样式颜色不可配置**：纯色遮盖（Blackout/纯色遮盖）样式固定使用硬编码的 `#101114` 近黑色，无法根据实际背景选择其他颜色，遮盖效果容易与被遮内容混淆。
2. **编辑器工具栏遮挡预览画面**：截图编辑器的工具栏和标注提示条悬浮在预览图上方，直接覆盖合成后的图像。用户在进行精细缩放、平移和区域选择时，无法看清需要遮盖的内容。
3. **Escape 键误关闭整个对话框**：当颜色选择弹出层（Radix Popover）打开时，用户第一次按 `Esc` 期望关闭弹出层，但实际会直接关闭整个截图编辑器，导致已编辑区域可能丢失。
4. **图标按钮几何形状被全局密度样式破坏**：截图编辑器工具栏中的图标按钮使用了 `size="sm"` 加 `h-6 w-6 p-0` 的局部尺寸覆盖，但被全局 UI 密度样式中的 `!important` 规则覆盖，按钮被拉伸成胶囊/椭圆，而不是预期的正方形或圆形图标按钮。

该问题不是服务不可用型事故，而是截图编辑器在交互体验、视觉一致性和功能完整性上的集中缺陷，影响用户完成截图标注的效率和准确性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-20 16:58:45 | feat(capture): 为纯色遮盖样式新增颜色选择器 | `0296595d` |
| 2026-08-20 17:08:22 | fix(capture): 将编辑器工具栏移出预览框 | `947eda6e` |
| 2026-08-20 17:21:29 | fix(ui): 图标按钮固定几何尺寸，UI 密度 CSS 不再干涉 | `99355dba` |

## 根因分析

### 问题 1：纯色遮盖颜色硬编码，区域数据模型未携带颜色

**文件**: `src/lib/windowCapture.ts`, `src/components/WindowCaptureDialog.tsx`

**问题**：纯色遮盖渲染函数固定使用 `#101114` 常量，`RedactionRegion` 数据结构没有颜色字段，自动识别候选区域的状态也只保存 `RedactionStyle`，导致无法为不同遮盖条选择不同颜色，颜色选择也无法纳入撤销/重做。

```typescript
// src/lib/windowCapture.ts — 问题代码
/** Classic solid redaction bar. */
const SOLID_REDACTION_COLOR = '#101114';

function fillRegion(
    ctx: CanvasRenderingContext2D,
    rect: { x: number; y: number; width: number; height: number },
    radius: number
): void {
    ...
    ctx.fillStyle = SOLID_REDACTION_COLOR;
    ctx.fillRect(rect.x, rect.y, rect.width, rect.height);
}

// src/components/WindowCaptureDialog.tsx — 问题代码
interface RegionSnapshot {
    /** Free-drawn redactions, in viewport coords (each carries its style). */
    custom: RedactionRegion[];
    /** Auto-detected candidates the user clicked to redact → their style. */
    picked: ReadonlyMap<string, RedactionStyle>; // 只有样式，没有颜色
}
```

**修复**：引入 `DEFAULT_SOLID_REDACTION_COLOR` 作为默认值，将可选 `color` 字段加入 `RedactionRegion`，修改 `fillRegion` 接收颜色参数，并让 `RegionSnapshot.picked` 存储 `{ style, color }`。这样每个区域都携带自己的颜色，不同遮盖条可以使用不同颜色，颜色选择也被纳入撤销/重做体系。

```typescript
// src/lib/windowCapture.ts — 修复代码
export const DEFAULT_SOLID_REDACTION_COLOR = '#101114';

interface RedactionRegion {
    ...
    /** Bar color for the 'solid' style; defaults to DEFAULT_SOLID_REDACTION_COLOR. */
    color?: string;
}

function fillRegion(
    ctx: CanvasRenderingContext2D,
    rect: { x: number; y: number; width: number; height: number },
    radius: number,
    color: string
): void {
    ...
    ctx.fillStyle = color;
}

// src/components/WindowCaptureDialog.tsx — 修复代码
interface RegionSnapshot {
    custom: RedactionRegion[];
    /** Auto-detected candidates the user clicked to redact → style + color. */
    picked: ReadonlyMap<string, { style: RedactionStyle; color?: string }>;
}

const currentStyleInfo = useCallback(
    (): { style: RedactionStyle; color?: string } =>
        styleRef.current === 'solid'
            ? { style: 'solid', color: redactColorRef.current }
            : { style: styleRef.current },
    []
);
```

### 问题 2：编辑器工具栏悬浮在预览画面上方，遮挡被编辑图像

**文件**: `src/components/WindowCaptureDialog.tsx`

**问题**：工具栏和红色遮盖模式提示条直接放在预览框内部，与合成后的截图区域重叠。用户缩放、平移或标注时无法看清需要遮盖的区域，尤其在对边缘内容进行精确遮盖时影响严重。

```tsx
// 问题代码结构：工具栏和提示条覆盖在预览画面上
<div
    ref={frameRef}
    className={cn(
        'relative flex-1 min-w-0 h-[52vh] rounded-lg border border-border/50 overflow-hidden select-none',
        mode === 'pan' ? (isPanning ? 'cursor-grabbing' : 'cursor-grab') : 'cursor-crosshair'
    )}
    style={CHECKER_STYLE}
    onPointerDown={handleFramePointerDown}
    onPointerMove={handleFramePointerMove}
    onPointerUp={handleFramePointerUp}
    onPointerCancel={handleFramePointerUp}
>
    {/* 预览画布 */}
    ...
    {/* 编辑器工具栏和提示条悬浮在预览画面上方 */}
</div>
```

**修复**：将工具栏和提示文本移出预览框，放到预览画面上方一个独立的 `h-7` 行中。左侧显示提示文本，右侧放置工具栏控件。预览框高度从 `52vh` 调整为 `50vh`，保证对话框整体高度不变。

```tsx
// 修复代码结构：工具栏独立成行，位于预览框上方
<div className="flex-1 min-w-0 flex flex-col gap-2">
    <div className="flex h-7 shrink-0 items-center justify-between gap-2">
        <div className="min-w-0 truncate text-[11px] text-muted-foreground">
            {mode === 'redact' ? t('capture.regionHint') : ''}
        </div>
        {/* Editor toolbar */}
        <div className="flex shrink-0 items-center gap-0.5">
            {/* 平移、标注、样式、颜色、撤销/重做、缩放按钮 */}
        </div>
    </div>
    <div
        ref={frameRef}
        className={cn(
            'relative h-[50vh] rounded-lg border border-border/50 overflow-hidden select-none',
            mode === 'pan' ? (isPanning ? 'cursor-grabbing' : 'cursor-grab') : 'cursor-crosshair'
        )}
        style={CHECKER_STYLE}
        onPointerDown={handleFramePointerDown}
        onPointerMove={handleFramePointerMove}
        onPointerUp={handleFramePointerUp}
        onPointerCancel={handleFramePointerUp}
    >
        {/* 预览画布 */}
    </div>
</div>
```

### 问题 3：全局 UI 密度 CSS 的 `!important` 规则覆盖图标按钮尺寸

**文件**: `src/index.css`, `src/components/ui/button.tsx`, `src/components/WindowCaptureDialog.tsx`

**问题**：`index.css` 中的 UI 密度样式块对所有 `[data-slot='button']` 强制注入 `min-height` 和 `padding`，并使用 `!important`。截图编辑器工具栏中本应通过 `h-6 w-6 p-0` 实现的正方形图标按钮被这些全局规则覆盖，实际渲染成胶囊/椭圆。

```css
/* src/index.css — 问题代码 */
[data-slot='button'] {
    min-height: var(--ui-density-control-height-default, 2.5rem) !important;
    padding-inline: var(--ui-density-control-padding-x, 1rem) !important;
    padding-block: var(--ui-density-control-padding-y, 0.55rem) !important;
}

[data-slot='button']:has(> svg:only-child) {
    padding-inline: calc(var(--ui-density-control-padding-x, 1rem) - 0.25rem) !important;
}
```

```tsx
// src/components/WindowCaptureDialog.tsx — 问题代码
<Button
    variant="ghost"
    size="sm"
    className={cn('h-6 w-6 p-0 rounded-full', mode === 'pan' && 'bg-muted text-foreground')}
    ...
>
```

**修复**：在 `button.tsx` 中新增固定几何尺寸的 `icon-xs` 尺寸变体，并让两条密度 CSS 规则排除所有 `data-button-size^='icon-'` 的选择器。截图编辑器工具栏迁移到 `size="icon-xs"`，关闭按钮使用 `size="icon"`。这建立了“图标按钮由组件变体拥有精确尺寸，密度 CSS 不干涉”的契约。

```tsx
// src/components/ui/button.tsx — 修复代码
const buttonVariants = cva(
    {
        variants: {
            size: {
                sm: 'h-8 rounded-xl gap-1.5 px-3 has-[>svg]:px-2.5',
                lg: 'h-10 rounded-xl px-6 has-[>svg]:px-4',
                icon: 'size-7 rounded-xl',
                // Fixed-geometry icon sizes: the density CSS in index.css
                // exempts every `icon-*` size from its !important min-height/
                // padding, so these are EXACTLY square.
                'icon-xs': 'size-6 rounded-md p-0',
            },
        },
        ...
    }
)
```

```css
/* src/index.css — 修复代码 */
[data-slot='button']:not([data-button-size^='icon-']) {
    min-height: var(--ui-density-control-height-default, 2.5rem) !important;
    padding-inline: var(--ui-density-control-padding-x, 1rem) !important;
    padding-block: var(--ui-density-control-padding-y, 0.55rem) !important;
}

[data-slot='button']:not([data-button-size^='icon-']):has(> svg:only-child) {
    padding-inline: calc(var(--ui-density-control-padding-x, 1rem) - 0.25rem) !important;
}
```

```tsx
// src/components/WindowCaptureDialog.tsx — 修复代码
<Button
    variant="ghost"
    size="icon-xs"
    className={cn('rounded-full', mode === 'pan' && 'bg-muted text-foreground')}
    ...
>
```

### 问题 4：全局 Escape 处理器未感知嵌套 Popper 弹出层

**文件**: `src/components/WindowCaptureDialog.tsx`

**问题**：对话框窗口级 `keydown` 处理器捕获到 `Escape` 后立即关闭整个截图对话框，即使 Radix Popover 颜色选择器已经打开。用户第一次按 `Esc` 时，期望先关闭颜色弹出层，但实际直接退出截图编辑，造成编辑进度可能丢失。

```typescript
// 问题代码
const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === 'Escape') {
        event.stopPropagation();
        setOpen(false);
    }
};
```

**修复**：在关闭对话框前检查页面中是否存在打开的 Radix Popper 内容节点，如果存在则直接返回，让 Radix 先处理 `Esc` 关闭弹出层。

```typescript
// 修复代码
const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === 'Escape') {
        // An open popover (the color pickers) claims Escape for itself —
        // fall through so Radix closes it instead of the whole dialog.
        if (document.querySelector('[data-radix-popper-content-wrapper]')) return;
        event.stopPropagation();
        setOpen(false);
    }
};
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `0296595d` | feat(capture): 为纯色遮盖样式新增颜色选择器，支持不同遮盖条使用不同颜色，并修复 `Esc` 关闭弹出层误关整个对话框的问题 |
| `947eda6e` | fix(capture): 将截图编辑器工具栏移出预览框，避免控件遮挡合成后的图像 |
| `99355dba` | fix(ui): 新增 `icon-xs` 固定几何图标按钮尺寸，修复密度 CSS 覆盖 `h-* w-* p-0` 导致的按钮胶囊化/椭圆化问题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉遮挡** | 高 | 悬浮工具栏覆盖预览图像，用户无法准确查看需要遮盖的区域 |
| **功能缺失** | 中 | 纯色遮盖只能使用固定近黑色，无法按需求选择颜色 |
| **误关闭** | 高 | 打开颜色选择器后按 `Esc` 会直接关闭整个截图编辑器，可能丢失已编辑的标注 |
| **可用性/视觉一致性** | 中 | 工具栏图标按钮被全局密度样式拉成胶囊/椭圆，不符合图标按钮的方形/圆形预期 |
| **数据完整性** | 低 | 颜色选择未纳入区域数据前，不同颜色无法保存或撤销/重做 |

## 经验教训

### 1. 图标按钮几何应由组件变体拥有，不应依赖局部类名与全局 `!important` 对抗

全局 UI 密度样式对所有按钮强制注入尺寸和 padding，导致局部 `h-* w-* p-0` 覆盖失效。正确做法是为固定几何图标按钮提供专用 `icon-*` 尺寸变体，并让全局规则明确排除这些变体。

**行动项**: 审查 `button.tsx` 和 `index.css` 的尺寸契约，确保未来新增图标按钮统一使用 `size="icon-xs"`，禁止使用 `size="sm"` 加 `h-* w-* p-0` 的局部覆盖。

### 2. 悬浮控件不应覆盖编辑内容区

在图像编辑器、预览框等需要精确查看内容的界面中，工具栏和提示条应布局在内容区外部，而不是使用绝对定位覆盖在画面上方。

**行动项**: 建立布局规范，所有编辑器工具栏必须位于内容区域外部的独立行或侧栏，禁止在预览画布上使用绝对定位放置交互控件。

### 3. 颜色和其他样式状态应属于数据结构，而不是渲染常量

将颜色硬编码在 `fillRegion` 中导致该样式不可配置，并且无法支持每个区域独立颜色和撤销/重做。修复后将颜色作为 `RedactionRegion` 的一部分，才实现了完整的编辑能力。

**行动项**: 审查画布渲染相关代码中是否还有硬编码颜色、线宽、透明度等样式常量，推动可配置样式状态进入数据模型。

### 4. 对话框级键盘事件必须感知嵌套弹出层

窗口级快捷键处理容易误伤嵌套 UI 组件。`Escape` 键在对话框、颜色选择器、确认框同时存在时需要明确优先级。

**行动项**: 在对话框组件中统一封装 `useDialogShortcuts` 或 `useEscapeHandler`，自动检查 Popper、Popover、Dialog 等嵌套层打开状态后再决定是否关闭当前层。

## 预防措施

### 短期

- [ ] 为截图编辑器增加视觉回归测试，覆盖工具栏不遮挡预览、纯色颜色选择、`Esc` 关闭弹出层后再关闭对话框等场景
- [ ] 审查 `src/index.css` 中所有 `!important` 规则，确认是否存在其他类似图标按钮的局部样式被覆盖问题
- [ ] 更新组件库文档，明确 `icon`、`icon-xs` 与 `sm`/`lg` 尺寸的适用场景
- [ ] 在代码评审中检查新按钮是否仍使用 `size="sm"` + `h-* w-* p-0` 的图标按钮写法

### 长期

- [ ] 建立 UI 密度样式与组件变体之间的尺寸契约，减少全局样式与局部几何尺寸的对抗
- [ ] 实现对话框内嵌套弹出层 Escape 处理的通用 Hook，统一优先级
- [ ] 将截图编辑器工具栏、颜色选择器和区域状态模型提取为独立可测试组件
- [ ] 为所有画布编辑工具（截图、图片标注等）建立样式属性数据模型，支持颜色、透明度等可配置项并纳入撤销/重做

## 相关文档

- `src/components/WindowCaptureDialog.tsx` - 截图编辑器主组件：工具栏布局、颜色选择器、Escape 处理、区域状态模型
- `src/lib/windowCapture.ts` - 纯色遮盖渲染逻辑，`DEFAULT_SOLID_REDACTION_COLOR` 与 `RedactionRegion.color` 字段
- `src/components/ui/button.tsx` - 按钮变体，新增 `icon-xs` 固定几何尺寸
- `src/index.css` - UI 密度样式块，新增 `icon-*` 豁免规则
- `CLAUDE.md` - UI 样式指南，新增图标按钮尺寸使用规范
- `src/locales/en.json` - 英文文案，新增 `solidColor` 标签
- `src/locales/ja.json` - 日文文案，新增 `solidColor` 标签
- `src/locales/zh.json` - 中文文案，新增 `solidColor` 标签