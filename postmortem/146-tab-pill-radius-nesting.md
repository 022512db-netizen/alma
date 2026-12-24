# Postmortem: 标签栏圆角同心嵌套修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-146 |
| **严重级别** | P3 - 低（UI 视觉缺陷） |
| **影响范围** | 所有使用 `TabsList` 标签栏的页面（Channels、Plugins、Providers、主题编辑器、MCP 等） |
| **发生时间** | 2026-07-10 07:07 ~ 2026-07-10 07:18 |
| **持续时间** | 约 11 分钟（首次修复无效到真正修复的间隔） |
| **修复 Commits** | 2 个 |

## 事故描述

标签栏的轨道背景（track）与活动标签（active pill）的圆角半径在视觉上未能同心嵌套。轨道使用 `rounded-md`（8px）配合 `p-1`（4px）内边距包裹一个 `rounded-sm`（6px）的活动标签，理论上外圆角应等于内圆角加内边距（6px + 4px = 10px），但实际 `rounded-md` 只有 8px，导致轨道圆角过小、无法与活动标签形成平滑的同心圆效果。用户所见即为标签栏角落不贴合、层次错乱，像是一个未完成的 UI 错误。

首次修复尝试将轨道圆角从 `rounded-md` 升级为 `rounded-lg`（10px），从数学上看刚好满足 `outer = inner + padding`。然而，这个修复被全局样式规则 `.settings-shell .rounded-{md,lg,xl,2xl}` 强制覆盖为 `12px`，导致轨道圆角被放大到 12px，而内部活动标签仅有 4.125px，视觉上反而更加突兀，修复完全无效。

最终修复采用任意值 `rounded-[calc(var(--radius-sm)+0.25rem)]`，通过计算 CSS 变量 `--radius-sm`（内圆角半径）加上 `0.25rem`（p-1 内边距），得到精确的 7.375px 同心外圆角，并绕过了全局强制规则的干扰，使所有标签栏在任意环境中都能正确显示。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-10 07:07 | 首次尝试修复：将轨道圆角从 `rounded-md` 改为 `rounded-lg`，但被全局样式覆盖无效 | `29cd4cd2` |
| 2026-07-10 07:18 | 最终修复：使用任意值 `calc(var(--radius-sm)+0.25rem)` 绕过全局覆盖，实现同心嵌套 | `02ca2d7b` |

## 根因分析

### 问题 1: 轨道与活动标签圆角数学不匹配

**文件**: `src/components/ui/tabs.tsx`

**问题**：`TabsList` 组件对外部轨道使用了 `rounded-md`（8px），但内部放置的活动标签采用 `rounded-sm`（6px），并且轨道带有 `p-1`（4px）内边距。根据同心圆角设计原则，外圆角半径应等于内圆角半径加上内边距，即 `6px + 4px = 10px`，而 `rounded-md` 的 8px 不足，造成角落偏移，视觉上标签栏的灰色背景与高亮标签之间没有平滑过渡。

```typescript
// 问题代码
className={cn(
    'flex items-center justify-center rounded-md bg-muted p-1 text-muted-foreground ...',
    className
)}
```

**修复**：将 `rounded-md` 替换为 `rounded-lg`，使外圆角达到 10px，数学上满足 `outer = inner + padding`。同时添加注释说明设计意图。

```typescript
// 修复代码 (Commit 29cd4cd2)
className={cn(
    // rounded-lg so the outer track nests concentrically with the inner rounded-sm
    // active pill: outer radius (10px) − p-1 padding (4px) = inner radius (6px).
    'flex items-center justify-center rounded-lg bg-muted p-1 text-muted-foreground ...',
    className
)}
```

### 问题 2: 全局样式强制覆盖 Tailwind 圆角类

**文件**: `src/components/ui/tabs.tsx`

**问题**：尽管 `rounded-lg` 在数学上正确，但项目全局样式表 `.settings-shell` 中存在一条高优先级规则，将 `.rounded-md`、`.rounded-lg`、`.rounded-xl`、`.rounded-2xl` 的 `border-radius` 全部强制重置为 `12px`。这导致轨道圆角实际被渲染为 12px，而此时活动标签的 `rounded-sm` 仅为 4.125px（基于 `--radius-sm` CSS 变量），外加 4px 内边距，内外圆角差异巨大，轨道角落明显超出标签，同心效果完全丧失。

```css
/* 项目全局样式 (仅作示意，未在 diff 中修改) */
.settings-shell .rounded-md,
.settings-shell .rounded-lg,
.settings-shell .rounded-xl,
.settings-shell .rounded-2xl {
    border-radius: 12px;
}
```

**修复**：放弃使用 Tailwind 预定义的圆角类，改为使用任意值语法 `rounded-[calc(var(--radius-sm)+0.25rem)]`，直接基于 CSS 变量 `--radius-sm` 计算外圆角。这样既能保证 `outer = inner + padding` 的精确性，又能彻底绕过 `.settings-shell` 的全局覆盖，且会随字体大小缩放，适应不同环境。

```typescript
// 修复代码 (Commit 02ca2d7b)
className={cn(
    // Track radius must equal the inner rounded-sm pill radius (--radius-sm) plus the
    // p-1 gap (0.25rem) so the corners nest concentrically. An ARBITRARY value is
    // required: `.settings-shell .rounded-md/lg/xl/2xl` is force-normalized to 12px,
    // which otherwise blows the track up to 12px around a ~4px pill and breaks nesting.
    'flex items-center justify-center rounded-[calc(var(--radius-sm)+0.25rem)] bg-muted p-1 text-muted-foreground ...',
    className
)}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `29cd4cd2` | 将轨道圆角从 `rounded-md` 改为 `rounded-lg`，意图实现同心嵌套，但被全局样式覆盖而无效 |
| `02ca2d7b` | 使用任意值 `calc(var(--radius-sm)+0.25rem)` 替换 `rounded-lg`，绕过全局强制规则，真正实现同心圆角 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉缺陷** | 低 | 标签栏轨道与活动标签圆角不匹配，层次感差，看起来像未完成的 UI |
| **用户体验下降** | 低 | 视觉不精致可能降低用户对产品品质的信任感 |
| **跨页面一致性受损** | 低 | 所有使用标签栏的页面均受影响，但仅限视觉层面 |

## 经验教训

### 1. 同心圆角依赖精确的数学关系

在 UI 组件中，当外部容器有内边距并包裹一个带圆角的子元素时，要实现同心嵌套效果，必须满足公式：`外圆角半径 = 内圆角半径 + 内边距`。任何偏差都会导致角落错位。开发视觉组件时应明确计算这些尺寸，并优先使用可被主题变量控制的动态值，而非硬编码的 Tailwind 工具类。

**行动项**: 在设计系统中文档化同心圆角计算规则，并要求 UI 组件使用基于 CSS 变量的圆角定义。

### 2. 全局样式覆盖会破坏组件封装

`.settings-shell` 对 `rounded-*` 类的强制覆盖是一种无差别的全局干预，虽然可能解决了特定页面的布局问题，但会严重破坏组件样式的可预测性。组件开发者在使用 Tailwind 类时无法预知这类覆盖，导致修复尝试失败。应当避免对通用 Tailwind 类进行全局强制覆盖，改用更精确的选择器或组件级变量控制。

**行动项**: 审查并移除或限制 `.settings-shell` 中对通用圆角类的覆盖，改用组件 prop 或 CSS 变量控制特定场景的样式。

### 3. 视觉 bug 虽小，但值得及时修复与验证

首次修复提交后，开发者可能未在受全局样式影响的环境中验证效果，导致修复无效并迅速被新的提交兜底。视觉缺陷的修复应搭配截图对比或视觉回归测试，尤其是在存在复杂样式层叠的项目中。

**行动项**: 在 CI 中引入对关键 UI 组件的截图对比测试，捕获类似圆角、阴影等视觉细节的回归。

## 预防措施

### 短期
- [ ] 在 `TabsList` 组件中添加单元测试，验证计算出的 `border-radius` 是否等于 `内圆角 + 内边距`
- [ ] 增加对 `.settings-shell` 下标签栏的视觉回归截图测试
- [ ] 排查项目中是否还有其他组件使用 `rounded-md/lg/xl/2xl` 但可能被全局覆盖影响的场景

### 长期
- [ ] 建立组件样式变量系统，将圆角、间距等设计令牌交由主题统一管理，减少对全局覆盖的依赖
- [ ] 将 `.settings-shell` 的全局覆盖重构为更具体的页面级样式或组件 prop，消除对其他组件的副作用
- [ ] 编写开发规范：禁止对 Tailwind 的通用工具类进行全局强制覆盖

## 相关文档

- `src/components/ui/tabs.tsx` - 标签栏组件文件，包含所有修改