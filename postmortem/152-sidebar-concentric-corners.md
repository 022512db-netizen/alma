# Postmortem: 侧边栏卡角与窗口圆角保持同心

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-152 |
| **严重级别** | P3 - 一般 (界面视觉一致性缺陷) |
| **影响范围** | 所有在 macOS 上调整过 UI 字体大小设置的用户，涉及设置窗口及三种侧边栏模式（简单/项目/GTD） |
| **发生时间** | 2026-07-13 |
| **持续时间** | 约 9 分钟（修复时间窗口） |
| **修复 Commits** | 2 个 |

## 事故描述

应用在 macOS 上使用了固定 26px 圆角半径（`rounded-[26px]`）的窗口，而内部的侧边栏卡片采用了硬编码的 `rounded-[18px]` 圆角，设计意图是窗口半径 (26px) 减去固定的 8px 间距。然而，侧边栏的边距 `m-2.5` 使用的是 rem 单位，会随着用户设置的 UI 字体大小（根字体大小）缩放，而窗口圆角始终为固定的像素值。这导致在不同的字体大小下，卡片圆角弧线与窗口圆角弧线不能保持同心——圆角之间的间隙在拐角处变得比直边处更紧或更松，破坏了视觉精致感。

该问题同时存在于设置窗口（SettingsWindow）以及三种侧边栏变体（Sidebar、ProjectSidebar、GTDSidebar）中。另外，圣诞节雪效覆盖层（SnowAccumulation）使用的 borderRadius 也硬编码为 18，与卡片实际圆角不同步。

问题发现后很快修复，但在字体大小非默认值的环境中，用户会持续看到细微的视觉不一致。默认字体大小（13px）下偏差约 0.125px，几乎不可见；但在较大的字体设置下（例如 16px），拐角间隙偏差可达约 0.8px，肉眼可察觉。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-13 19:28 | 修复设置窗口侧边栏圆角同心问题 | `77716f24` |
| 2026-07-13 19:37 | 修复所有侧边栏模式及雪效覆盖层的圆角同心问题 | `139b2acd` |

## 根因分析

### 问题 1：设置窗口侧边栏圆角硬编码导致不同心

**文件**: `src/pages/SettingsWindow.tsx`

**问题**：设置窗口的侧边栏使用了 `rounded-[18px]`，假定有一个固定的 8px 内边距（26-18）。但实际上边距是 `m-2`（0.5rem，在根字体 16px 时为 8px，但在应用默认根字体 13px 下为 6.5px）。圆角弧的偏移量为 1.5px，导致圆角间隙比直边间隙更紧约 0.6px，视觉上圆角显得“卡”住了。

```typescript
// 问题代码
// 窗口: rounded-[26px], 侧边栏: m-2, 硬编码 rounded-[18px]
<div className={`... ${isMac ? 'rounded-[18px] before:...before:rounded-[18px] ...' : 'rounded-md'}`}
```

**修复**：将内圆角改为动态计算 `calc(26px - 0.5rem)`，使得内圆角半径跟随边距（rem）自动调整，与窗口的固定圆角始终保持同心。

```typescript
// 修复代码
<div className={`... ${isMac ? 'rounded-[calc(26px_-_0.5rem)] before:...before:rounded-[calc(26px_-_0.5rem)] ...' : 'rounded-md'}`}
```

### 问题 2：三种侧边栏及伪元素圆角硬编码

**文件**: `src/components/Sidebar.tsx`, `ProjectSidebar.tsx`, `GTDSidebar.tsx`

**问题**：三个侧边栏组件均使用 `m-2.5`（0.625rem）作为边距，圆角硬编码为 `rounded-[18px]`。当根字体大小变化时，边距变化而圆角不变，弧线中心偏移。同样的问题也存在于 `before:` 伪元素的高光渐变边框上，它们同样使用了 `before:rounded-[18px]`。

```typescript
// 问题代码 (以 Sidebar.tsx 为例)
'm-2.5 bg-background ...',
isMac ? 'rounded-[18px]' : 'rounded-md',
...
isMac && 'before:absolute before:inset-0 before:rounded-[18px] before:bg-gradient-to-r ...'
```

**修复**：将所有硬编码的 `18px` 替换为 `calc(26px - 0.625rem)`，使卡片圆角半径始终等于窗口半径减去实际边距，保证同心。

```typescript
// 修复代码
'm-2.5 bg-background ...',
isMac ? 'rounded-[calc(26px_-_0.625rem)]' : 'rounded-md',
...
isMac && 'before:absolute before:inset-0 before:rounded-[calc(26px_-_0.625rem)] before:bg-gradient-to-r ...'
```

### 问题 3：雪效覆盖层 borderRadius 硬编码

**文件**: `src/components/PersistentSidebar.tsx`

**问题**：圣诞节效果的 `SnowAccumulation` 组件使用 `borderRadius={18}` 绘制堆雪圆角。当卡片圆角改为动态后，雪效的圆角仍为固定值，导致雪与卡片拐角错位。

```typescript
// 问题代码
<SnowAccumulation variant="piling-rounded" borderRadius={18} heightScale={0.55} showSparkles={false} />
```

**修复**：根据当前的 UI 字体大小设置动态计算 borderRadius，使其与卡片的 `rounded-[calc(26px_-_0.625rem)]` 保持一致。

```typescript
// 修复代码
<SnowAccumulation
    variant="piling-rounded"
    borderRadius={26 - 0.625 * (settings?.ui?.fontSize ?? UI_FONT_SIZE_DEFAULT)}
    heightScale={0.55}
    showSparkles={false}
/>
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `77716f24` | 修复设置窗口侧边栏圆角，使其与窗口圆角同心 |
| `139b2acd` | 修复所有侧边栏模式（简单/项目/GTD）及雪效覆盖的圆角，保持与窗口圆角同心 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉不一致** | 低 | 在非默认字体大小下，侧边栏圆角与窗口圆角不同心，边距在拐角处感觉更紧或更松 |
| **精细度下降** | 低 | 破坏了 macOS 风格窗口统一的圆角韵律感，使界面显得不够精致 |
| **雪效错位** | 低 | 圣诞节雪效拐角与卡片拐角不匹配，视觉上轻微脱离 |

## 经验教训

### 1. 避免混合使用 rem 边距与固定 px 圆角计算同心几何

当窗口圆角使用固定 px，而元素边距使用 rem（依赖根字体大小）时，内圆角半径必须使用动态计算（`calc()`）导出，否则二者无法在所有字体设置下保持同心。直接在 CSS 中写死一个像素值会假设根字体大小是设计稿的基准值，这在可调字体大小的应用中不成立。

**行动项**: 审查所有使用固定圆角并配合 rem 边距的组件，确保圆角与边距的数学关系通过 CSS `calc()` 表达。

### 2. 关联视觉效果组件需共享同一个几何数据源

雪效覆盖层和卡片圆角属于两个独立组件，但它们的拐角半径必须相等。硬编码数值在不同步修改时容易遗漏。更好的做法是将公共半径计算提取为常量或 CSS 变量，单一数据源保证一致性。

**行动项**: 将窗口内所有需要同心圆角的半径计算统一为 CSS 自定义属性（例如 `--inner-radius`），由父容器定义，子组件引用。

### 3. 视觉回归测试应覆盖多字体大小场景

此问题在默认字体下几乎不可见，仅在用户调整 UI 字体后才显现，常规的视觉回归测试（只跑默认配置）无法捕获。需要增加边界尺寸的测试用例。

**行动项**: 在 UI 测试矩阵中加入最小/默认/最大字体大小的组合，确保圆角等 rem 敏感属性正确。

## 预防措施

### 短期

- [ ] 审查项目中所有 `rounded-*` 与 `m-*`/`p-*` 搭配使用的场景，标记可能受字体缩放影响的硬编码组合。
- [ ] 将窗口-侧边栏圆角半径关系抽象为一个 Tailwind 自定义 utility 或 CSS 变量，避免重复计算和硬编码。

### 长期

- [ ] 建立设计系统的间距/圆角响应式规范，要求任何依赖“窗口半径减去边距”的模式必须使用 `calc()` 或自定义属性。
- [ ] 在 E2E 或视觉测试框架中增加字体大小变化的矩阵测试，自动检测圆角偏移。

## 相关文档

- `src/pages/SettingsWindow.tsx` - 设置窗口侧边栏，首次发起修复
- `src/components/Sidebar.tsx` - 简单模式侧边栏
- `src/components/ProjectSidebar.tsx` - 项目模式侧边栏
- `src/components/GTDSidebar.tsx` - GTD 模式侧边栏
- `src/components/PersistentSidebar.tsx` - 常驻侧边栏的雪效覆盖层