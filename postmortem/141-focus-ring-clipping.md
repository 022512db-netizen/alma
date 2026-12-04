# Postmortem: 焦点环被裁剪的界面溢出问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-141 |
| **严重级别** | P3 - 中低严重度（界面可用性与可访问性问题） |
| **影响范围** | 使用键盘导航或依赖 `focus-visible` 焦点提示的用户；受影响区域包括提示输入工具栏（PromptInputTools）以及项目侧边栏滚动列表（ProjectSidebar） |
| **发生时间** | 2026-06-11 01:50 ~ 2026-06-11 02:01 |
| **持续时间** | 约 11 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故是一个前端界面层面的可访问性与交互反馈问题：多个容器在使用 `overflow-hidden` 或滚动裁剪时，没有为子元素的 `focus-visible` 焦点环预留足够的可视空间，导致按钮或列表行在获得焦点时，其 3px 外扩焦点环被容器边界“切平”或部分遮挡。

问题主要出现在两个位置：

1. **提示输入工具栏**：工具栏容器仅进行了垂直方向的留白补偿（`py-1 -my-1`），但没有处理水平方向。因此，位于最左侧的文件上传按钮和最右侧的模型选择组合框，在键盘聚焦时，焦点环会在左右边缘被裁剪。
2. **项目侧边栏虚拟列表**：滚动容器启用了 `overflow-y-auto overflow-x-hidden`，但容器边界与聚焦行之间没有足够缓冲区。结果是列表项在顶部、左侧和底部边缘的焦点环会被裁剪；右侧也只有极小的滚动条 gutter 空间，无法完整容纳焦点环。

该问题不会导致数据错误或状态污染，但会直接影响：
- 键盘导航时的可见焦点反馈
- 可访问性一致性
- 用户对当前选中/聚焦元素的识别能力
- UI 细节质量与专业感知

对于依赖键盘操作、无障碍辅助工具，或仅通过视觉焦点环判断当前操作位置的用户，这属于明显的交互缺陷。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-06-11 01:50 | 修复提示输入工具栏溢出裁剪，避免首尾按钮焦点环被切断 | `93b2a577` |
| 2026-06-11 02:01 | 修复项目侧边栏滚动容器裁剪，避免列表行焦点环在边缘被切断 | `f1f3a7f1` |

## 根因分析

### 核心问题：容器裁剪策略与焦点环绘制模型不匹配

本次事故的根因不是单一功能逻辑错误，而是**布局容器的 overflow 裁剪行为**与**焦点环的视觉外扩渲染方式**之间存在设计不一致。

在现代 UI 组件中，焦点环通常通过 `outline`、`box-shadow` 或类似 ring 机制绘制在元素边界之外。这意味着：

- 即使元素本身尺寸完全位于容器内部，
- 其焦点态的可视装饰仍可能超出容器盒模型边界，
- 一旦父容器设置了 `overflow-hidden` 或滚动裁剪，外扩部分就会被截断。

本次两个问题都属于同一类根因：
1. 容器需要裁剪内容以保持布局整洁；
2. 但没有为焦点可视样式预留“呼吸空间”；
3. 最终导致边缘元素的焦点环被截断。

### 问题 1: PromptInputTools 仅做垂直补偿，未覆盖水平焦点环外扩

**文件**: `src/components/ai-elements/prompt-input.tsx`

**问题**：  
`PromptInputTools` 组件使用了 `overflow-hidden` 来控制工具栏内部内容溢出，并通过 `py-1 -my-1` 为上下方向提供额外空间。但焦点环是四周外扩的，首个按钮和最后一个按钮的焦点环在水平方向同样需要缓冲区。由于左右没有补偿空间，导致边缘控件在获得 `focus-visible` 状态时，其 3px 焦点环被容器左右边界直接裁剪。

从用户表现上看：
- 最左侧按钮（例如文件上传）左边焦点环被切断
- 最右侧控件（例如模型切换 combobox）右边焦点环被切断
- 焦点样式看起来不完整、不对称，影响键盘导航体验

```typescript
// 问题代码
export const PromptInputTools = ({ className, ...props }: PromptInputToolsProps) => (
    <div className={cn('flex items-center gap-1 min-w-0 py-1 -my-1 overflow-hidden', '[&_button:first-child]:rounded-bl-xl', className)} {...props} />
);
```

**修复**：  
将仅垂直方向的补偿改为四周统一补偿：`p-1 -m-1`。这样在不改变整体视觉占位的前提下，为容器四边都增加了额外的绘制空间，使焦点环能够完整显示，同时继续保留 `overflow-hidden` 的布局约束效果。

这是一种典型的“扩展裁剪盒（clip box）但保持视觉对齐”的修复方式：
- `p-1`：增加内边距，给焦点环留下可见空间
- `-m-1`：使用负外边距抵消布局位移，避免组件整体尺寸在父布局中发生可见偏移

```typescript
// 修复代码
export const PromptInputTools = ({ className, ...props }: PromptInputToolsProps) => (
    <div className={cn('flex items-center gap-1 min-w-0 p-1 -m-1 overflow-hidden', '[&_button:first-child]:rounded-bl-xl', className)} {...props} />
);
```

### 问题 2: ProjectSidebar 滚动容器的裁剪边界过紧，虚拟列表行焦点环被边缘截断

**文件**: `src/components/ProjectSidebar.tsx`

**问题**：  
项目侧边栏中的列表容器是一个可滚动区域，使用了：

- `overflow-y-auto`
- `overflow-x-hidden`

这类滚动容器天然会对其内容进行裁剪。原始实现中仅有 `pr-0.5`，主要用于为滚动条 gutter 留出少量空间，但对列表行在左、上、下方向获得焦点时的 ring 外扩完全没有预留空间。结果是：

- 列表顶部第一项聚焦时，上边焦点环被裁剪
- 靠左布局的行聚焦时，左边焦点环被裁剪
- 底部项在边界附近聚焦时，下边焦点环被裁剪
- 右侧虽然有 `0.5` 的 gutter，但不足以完整容纳 3px 焦点环

由于该区域还是虚拟列表/滚动列表，这种问题更容易被忽略：列表本身行为正常、滚动正常、点击正常，但键盘聚焦的可视反馈却不完整，属于典型的“功能可用但可访问性退化”。

```typescript
// 问题代码
className={cn(
    'h-full overflow-y-auto overflow-x-hidden pr-0.5 sidebar-scroll-area transition-colors duration-200',
    isDroppingProject && 'rounded-lg border-2 border-dashed border-primary/40 bg-primary/[0.04]'
)}
```

**修复**：  
通过分别在四个方向增加 padding 并使用对应负 margin 抵消布局变化，扩大滚动容器的裁剪盒。同时右侧采用 `pr-1 -mr-0.5`，在保留原有滚动条 gutter 视觉平衡的同时，为右侧焦点环提供更多空间。

修复后的设计意图非常明确：
- `pl-1 -ml-1`：修复左侧焦点环裁剪
- `pt-1 -mt-1`：修复顶部焦点环裁剪
- `pb-1 -mb-1`：修复底部焦点环裁剪
- `pr-1 -mr-0.5`：在保持右侧滚动条 gutter 视觉效果的同时，为焦点环增加可见空间

```typescript
// 修复代码
className={cn(
    // p-1/-m-1 (and pr-1/-mr-0.5, preserving the 2px scrollbar gutter) expand the
    // clip box so row focus rings aren't cut flat at the scroll-container edges.
    'h-full overflow-y-auto overflow-x-hidden pl-1 -ml-1 pt-1 -mt-1 pb-1 -mb-1 pr-1 -mr-0.5 sidebar-scroll-area transition-colors duration-200',
    isDroppingProject && 'rounded-lg border-2 border-dashed border-primary/40 bg-primary/[0.04]'
)}
```

### 问题 3: 组件样式评审更关注静态布局，未覆盖键盘焦点态与容器边缘交互

**文件**: `src/components/ai-elements/prompt-input.tsx`, `src/components/ProjectSidebar.tsx`

**问题**：  
从两个修复点的共同模式可以看出，此问题并非偶发，而是样式设计过程中的系统性遗漏：

- 组件在默认静态状态下外观正常
- 鼠标操作下也不容易暴露问题
- 只有在键盘导航进入 `focus-visible` 状态，且焦点落在容器边缘元素时才明显出现
- 容器同时又具有 `overflow-hidden` / `overflow-auto` 等裁剪属性

这说明在组件开发和评审过程中，**缺少“聚焦态 + 边缘元素 + 裁剪容器”组合场景的系统检查**。  
本质上，这是一个设计/评审覆盖不足的问题，而不是简单的单点 CSS 拼写错误。

**修复**：  
本次通过两处具体代码修复消除了已知问题，但更重要的是建立统一认知：任何带有焦点环的交互元素，只要放在裁剪型容器内，都必须显式评估 ring 的可见边界。

由于该问题不是通过单一代码片段引入，而是由样式模式导致，因此这里不展示额外代码变更；其修复体现在上述两个组件的具体补偿策略中。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `93b2a577` | fix(prompt-input): stop toolbar overflow-hidden from clipping focus rings |
| `f1f3a7f1` | fix(sidebar): stop scroll-container overflow from clipping row focus rings |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **键盘可访问性下降** | 中 | 键盘用户在工具栏和侧边栏导航时，无法完整看到当前焦点位置 |
| **视觉反馈不完整** | 中 | 焦点环在容器边缘被裁剪，导致控件选中状态看起来不完整或不对称 |
| **可用性困惑** | 低 | 用户可能误判当前是否已聚焦某个按钮或列表项 |
| **无障碍体验退化** | 中 | 对依赖 `focus-visible` 焦点提示的用户不友好，降低界面对辅助导航的支持质量 |
| **品牌与界面质量感知受损** | 低 | UI 呈现出现“被切边”的细节瑕疵，影响产品精致度 |

## 经验教训

### 1. `overflow` 容器必须与焦点样式一起设计

任何设置了 `overflow-hidden`、`overflow-auto`、`overflow-x-hidden` 或 `overflow-y-auto` 的容器，都不应只从内容裁剪和布局角度考虑，还必须同步评估子元素的焦点环、阴影、悬浮描边等“越界绘制”样式。

如果交互控件位于容器边缘，外扩视觉效果极易被截断。

**行动项**: 建立样式评审清单，要求对所有裁剪型容器检查其内部交互元素的 `focus-visible`、hover ring、drag outline 是否会被裁剪。

### 2. 静态视觉正常，不代表状态视觉完整

本次两个问题在默认状态下都几乎不可见，只有在键盘聚焦时才会暴露。这说明当前评审流程偏向静态 UI，对组件状态空间覆盖不足，尤其缺少以下组合验证：
- 默认态
- hover 态
- focus-visible 态
- disabled 态
- 边缘元素态
- 滚动容器内态

**行动项**: 在组件验收中加入“状态矩阵”检查，至少覆盖首项、末项、顶部、底部、滚动边缘等场景。

### 3. 负 margin + padding 是有效补偿手段，但应形成标准模式

本次修复都采用了相同思路：通过 padding 扩大容器内部可绘制区域，再通过负 margin 抵消外部布局变化。这种模式在处理 ring 被裁剪时非常有效，但如果缺少规范，容易各组件各自实现、尺度不统一。

**行动项**: 抽象并沉淀一套统一的“focus-ring safe area”样式规范或工具类，明确 1px / 2px / 3px ring 时对应的推荐补偿值。

## 预防措施

### 短期
- [ ] 对所有包含 `overflow-hidden`、`overflow-auto` 的交互容器进行一次专项审查
- [ ] 为提示输入工具栏、侧边栏列表增加键盘导航手动回归用例
- [ ] 补充视觉回归截图，覆盖首个/最后一个按钮与列表首尾项的 `focus-visible` 状态
- [ ] 在设计评审和前端 Code Review 模板中加入“焦点环是否被裁剪”检查项

### 长期
- [ ] 建立统一的可访问性样式规范，定义焦点环、描边、阴影在裁剪容器中的标准补偿策略
- [ ] 为关键组件引入自动化视觉回归测试，重点覆盖 keyboard focus 场景
- [ ] 在组件库层面提供可复用的“安全焦点容器”封装，减少手写 `p-* / -m-*` 的重复实现
- [ ] 将无障碍与键盘导航检查纳入发布前验收流程，而不仅是功能正确性验收

## 相关文档

- `src/components/ai-elements/prompt-input.tsx` - 提示输入工具栏与工具按钮容器实现
- `src/components/ProjectSidebar.tsx` - 项目侧边栏滚动列表与虚拟化列表容器实现