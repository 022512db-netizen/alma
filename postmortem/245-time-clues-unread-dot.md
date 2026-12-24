# Postmortem: 时间线索未读点修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-245 |
| **严重级别** | P3 - 轻微 (UI 样式 / 视觉缺陷) |
| **影响范围** | 打开时间线索（Time Clues）弹窗，查看未读标记或使用自定义日期范围的用户 |
| **发生时间** | 2026-09-16 11:27 ~ 2026-09-16 11:55 (+0800) |
| **持续时间** | 约 28 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

时间线索（Time Clues）弹窗中存在两个相互叠加的 UI 样式缺陷：

1. **未读红点定位错误**：列表中未读行的红点使用 `absolute left-0` 定位，本意是放在左侧空白槽（gutter）中，但由于行 hover 表面使用了 `-mx-3` 左右出血，红点实际落在摘要正文首个字符上方，遮挡内容。第一次修复尝试将其改为固定像素偏移 `-left-[21px]`，但在滚动容器 `px-6` 间距下，该固定偏移越过了 padding 边缘，红点被 `overflow` 裁剪，只露出边缘。

2. **Apply 按钮与日期输入框样式不匹配**：自定义日期区间的 Apply 按钮最初使用了受 UI 密度系统管理的 `<Button variant="secondary" size="sm">` 组件，密度 CSS 通过 `!important` 增加了最小高度和内边距，导致按钮比旁边两个原生日期输入框更高、字号更大。第一次修复将其改为普通 `<button>`，但随后发现原生日期控件与按钮在相同 padding / line-height 下仍存在 0.75px 高度差，需要显式统一高度。

该问题属轻微视觉缺陷，不涉及数据安全或功能不可用，但会影响时间线索列表中未读状态的识别与自定义日期筛选区的操作体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-16 11:27 | 修复未读点未落入左侧槽、Apply 按钮与日期输入不匹配的问题 | `148cca96` |
| 2026-09-16 11:55 | 修复未读点被弹窗边缘裁剪、日期输入与 Apply 存在 0.75px 高度差的问题 | `c83fac67` |

## 根因分析

### 问题 1：未读点定位基准错误，覆盖正文首字符

**文件**: `src/components/references/TimeCluesEntry.tsx`

**问题**：未读点的绝对定位使用了 `left-0`。在 `TimeClueRow` 中，`li` 虽然设置了 `relative`，但行的 hover 表面向外出血 `-mx-3`，因此 `left-0` 不是左侧空白槽的位置，而是摘要文本区域的起始位置。红点因此落在正文第一个字符上方。

```tsx
// 问题代码
{unread && <span className="absolute left-0 top-[19px] size-1.5 rounded-full bg-red-500" aria-label={t('timeClues.unreadOne')} />}
```

**修复**：首次修复将偏移量从 `left-0` 调整为 `-left-[21px]`，试图把红点移入弹窗 padding 与行 hover 出血之间的空白槽中。

```tsx
// 修复代码
{unread && <span className="absolute -left-[21px] top-[19px] size-1.5 rounded-full bg-red-500" aria-label={t('timeClues.unreadOne')} />}
```

### 问题 2：Apply 按钮使用受密度管理的 Button 组件，与日期输入框不匹配

**文件**: `src/components/references/TimeCluesEntry.tsx`

**问题**：自定义日期区间的 Apply 按钮最初使用了 `<Button variant="secondary" size="sm">`。该组件受 UI 密度 CSS 管理，密度样式会通过 `!important` 增大 `min-height` 和 `padding`，导致按钮比旁边两个日期输入框高，字体也更大，破坏表单视觉一致性。

```tsx
// 问题代码
<Button variant="secondary" size="sm" type="submit">
    {t('timeClues.apply')}
</Button>
```

**修复**：将 Apply 改为普通 `<button>` 元素，使用与日期输入框相同的边框、背景、内边距和字号，避免受密度系统干扰。

```tsx
// 修复代码
<button
    type="submit"
    className="rounded-md border border-border bg-muted/60 px-3 py-1.5 text-xs font-medium text-foreground outline-none transition-colors hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none"
>
    {t('timeClues.apply')}
</button>
```

### 问题 3：固定 px 偏移不可靠，且未显式统一日期输入与 Apply 高度

**文件**: `src/components/references/TimeCluesEntry.tsx`

**问题**：第一次修复使用了固定 `-left-[21px]` 来定位未读点，但滚动容器的 `px-6` 间距为 `1.5rem`，在默认 13px 根字号下等于 19.5px。固定 21px 偏移越过了 padding 边缘，红点落到 overflow 容器之外，被裁剪得只剩一部分。此外，日期输入框和 Apply 按钮虽然使用了一致的 padding 和 line-height，但原生 date 控件本身渲染高度比按钮高出 0.75px，仍然存在肉眼可见的高度差。

```tsx
// 问题代码
{unread && <span className="absolute -left-[21px] top-[19px] size-1.5 rounded-full bg-red-500" aria-label={t('timeClues.unreadOne')} />}

// 日期输入框
className="min-w-0 rounded-md border border-border bg-background px-2 py-1.5 text-foreground [color-scheme:light] dark:[color-scheme:dark]"

// Apply 按钮
className="rounded-md border border-border bg-muted/60 px-3 py-1.5 text-xs font-medium text-foreground outline-none transition-colors hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none"
```

**修复**：将未读点的水平偏移量改为 `rem`，使其随 UI 密度和根字号缩放，不再越出滚动容器；垂直位置也改为 `rem`，使其与摘要正文垂直中心对齐。同时给两个日期输入框和 Apply 按钮统一显式 `h-7`，移除不可靠的 `py-1.5`，以消除原生 date 控件与按钮之间的高度差。

```tsx
// 修复代码
{unread && <span className="absolute -left-[1.3125rem] top-[1.1875rem] size-1.5 rounded-full bg-red-500" aria-label={t('timeClues.unreadOne')} />}

// 日期输入框
className="h-7 min-w-0 rounded-md border border-border bg-background px-2 text-foreground [color-scheme:light] dark:[color-scheme:dark]"

// Apply 按钮
className="h-7 rounded-md border border-border bg-muted/60 px-3 text-xs font-medium text-foreground outline-none transition-colors hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none"
```

## 引起事故的 Commits

| 根因 | 说明 |
|------|------|
| 未读点绝对定位使用 `left-0` | 没有考虑行 hover 表面 `-mx-3` 出血，导致红点覆盖正文首字符 |
| Apply 按钮使用密度管理的 `<Button>` | 密度 CSS 用 `!important` 增大高度和字号，与原生日期输入框不匹配 |
| 固定 px 偏移与缺失显式高度 | 固定 `21px` 偏移在 13px 根字号下越界被裁剪；原生 date 控件与普通按钮仍存在高度差 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `148cca96` | 修复未读点未落在左侧槽、Apply 按钮与日期输入不匹配的问题 |
| `c83fac67` | 修复未读点被弹窗边缘裁剪、日期输入与 Apply 存在 0.75px 高度差的问题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **内容遮挡** | 轻微 | 未读红点覆盖时间线索摘要的首字符，影响阅读 |
| **未读状态不可见** | 轻微 | 未读红点被弹窗边缘裁剪，只剩边角可见，可能被用户忽略 |
| **表单控件不对齐** | 轻微 | Apply 按钮与日期输入框高度、字号不一致，视觉不协调 |
| **日期/按钮高度差** | 轻微 | 原生 date 控件与 Apply 按钮存在 0.75px 高度差，细节不精致 |

## 经验教训

### 1. 绝对定位应避免使用假设容器尺寸的固定像素偏移

在 UI 密度系统中，容器间距会随根字号变化。固定 `px` 偏移可能在某一种密度下正常，在另一种密度下越界或被裁剪。应优先使用 `rem`、百分比或 flex/grid 布局表达位置关系。

**行动项**: 审查时间线索组件及其他组件中的 arbitrary `px` 定位值，统一改为基于 spacing token 的 `rem` 值，或改为 flex/grid 布局。

### 2. 嵌入原生控件的表单按钮不应直接使用受密度管理的通用 Button 组件

`Button` 组件受密度 CSS 影响，其 `!important` 样式会覆盖局部样式，导致与原生 `input[type=date]` 等表单控件不匹配。应使用与输入控件样式一致的普通按钮，或提供“无密度”变体。

**行动项**: 建立表单场景下的按钮/输入框样式规范，新增 `InputGroup` 或 `FormControl` 级别的组合组件，统一高度和对齐方式。

### 3. 同一视觉 bug 的修复需要在多密度/多根字号下回归验证

第一次修复在默认 16px 根字号下可能可行，但在实际 UI 密度根字号 13px 下导致红点被裁剪。视觉修复不能只依赖单一环境下的目测验证。

**行动项**: 将时间线索弹窗纳入视觉回归测试，覆盖默认密度和 13px 根字号密度；对绝对定位元素增加 overflow 裁剪检测。

## 预防措施

### 短期

- [ ] 审查 `TimeCluesEntry.tsx` 中其他绝对定位样式，替换为 `rem` 或 spacing token
- [ ] 增加时间线索弹窗的视觉回归测试，覆盖未读红点显示、日期筛选区对齐
- [ ] 检查所有弹窗中类似 `left-0` / `-left-[...]` 的定位与 `overflow` 容器组合

### 长期

- [ ] 建立表单控件密度对齐规范，原生 `input`、`button` 统一使用显式高度和字号
- [ ] 对 UI 密度系统增加多根字号（如 13px、16px）下的 CI 截图对比
- [ ] 将时间线索行结构调整为 flex/grid 布局，使用专用 gutter 显示未读点，取代绝对定位

## 相关文档

- `src/components/references/TimeCluesEntry.tsx` - 时间线索弹窗组件；未读点、日期输入框和 Apply 按钮的全部修复改动