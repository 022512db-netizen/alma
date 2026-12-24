# Postmortem: Win98主题样式修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-172 |
| **严重级别** | P3 - 轻微 (视觉样式缺陷) |
| **影响范围** | 所有启用 Win98 主题的用户，主要集中在设置页面 (MCP、插件、用量统计等) |
| **发生时间** | 2026-07-28 |
| **持续时间** | 约 4 分钟 (问题修复在两个连续提交中完成) |
| **修复 Commits** | 2 个 |

## 事故描述

在 Win98 主题下，设置页面的多个区域出现样式异常，未能还原经典 Windows 98 的视觉语言。用户反馈主要集中在：

1. **MCP 设置页面“看起来坏掉了”**：子选项卡列表 (如 Marketplace / Installed) 被渲染为全宽的现代网格片段，再加上厚重的凸起边框，形成“半窗口大板”的视觉效果，与 Win98 的紧凑标签行风格相悖。
2. **卡片组件堆叠造成“框中框”噪音**：设置页面内的卡片直接套用了通用的 `raised` 凸起窗口浮雕，导致 MCP、Usage、Providers 等页面内的多层卡片变成层层嵌套的窗框，视觉混乱。
3. **滚动列表边界不可见**：卡片位于可滚动容器内时，滚动视口的边界完全没有凹陷井格 (sunken well) 的视觉提示，导致顶部卡片标题被裁切时看起来像是布局破损，而非正常滚动。
4. **用量图表配色现代**：Usage 图表的蓝色系清新配色调性不符合 Win98 的 VGA 经典调色板 (海军蓝、墨绿、紫色、栗色、橄榄色)。

该问题仅影响外观，不涉及功能损坏或数据安全，严重程度较低。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 07-28 23:27 | 修复设置页面中的子选项卡布局与卡片 GROUP BOX 样式，调整 Usage 图表配色 | `de9f7f41` |
| 07-28 23:31 | 进一步修正嵌套卡片与滚动容器的边框层级，为滚动区域添加凹陷视口帧 | `04fc5b61` |

## 根因分析

### 问题 1：卡片未区分上下文层级，统一使用凸起浮雕导致视觉噪音

**文件**: `src/themes/win98.css`

**问题**：设置页面中的所有卡片直接套用了全局的 `raised` 边框凸起样式，导致当多张卡片堆叠时 (例如 MCP 卡片列表、插件列表)，形成类似窗口嵌套的“框中框”效果。正确的 Win98 视觉语法应该使用蚀刻沟槽 (etched groove) 来表现 GROUP BOX，即凹陷线条。

```css
/* 全局卡片默认边框 (并非本次引入，但问题源于未覆盖) */
/* 原有代码中卡片未在设置壳内被特别处理，继承了凸起浮雕 */
```

**修复**：为 `.settings-shell` 内的卡片显式定义 GROUP BOX 的凹槽边框，用双重 `inset` 阴影模拟 Win98 风格。同时，针对卡片密集或嵌套的区域 (如卡片内部再嵌套卡片、滚动容器内的卡片)，进一步降级为更细的凹陷状态栏细线，避免“一框一层”原则被破坏。

```css
/* 修复代码：卡片显示为 98 风格的 GROUP BOX (蚀刻沟槽) */
:root[data-base46-theme='win98'] .settings-shell [data-slot='card'] {
    box-shadow:
        inset 1px 1px var(--w98-button-shadow),
        inset -1px -1px var(--w98-button-highlight),
        inset 2px 2px var(--w98-button-highlight),
        inset -2px -2px var(--w98-button-shadow);
}

/* 嵌套卡片或滚动列表内的卡片降级为细凹陷轮廓 */
:root[data-base46-theme='win98'] .settings-shell [data-slot='overflow-container'] [data-slot='card'],
:root[data-base46-theme='win98'] .settings-shell [data-slot='card'] [data-slot='card'] {
    box-shadow:
        inset 1px 1px var(--w98-button-shadow),
        inset -1px -1px var(--w98-button-highlight);
}
```

### 问题 2：子页选项卡列表布局现代化，不符合 Win98 尺寸行为

**文件**: `src/themes/win98.css`

**问题**：MCP 等页面的水平选项卡列表 (`role="tablist"`) 默认采用现代前端框架的网格布局，表现为全宽块级元素，加上主题的浮雕效果后变成一块醒目的“半窗口宽”的厚板。而经典 Win98 的标签行应该仅仅包裹选项卡自身宽度，呈现紧凑的单行风格。

```css
/* 问题代码：未对非顶部导航的 tablist 进行特殊处理，其默认宽度为 100% */
```

**修复**：为水平方向且非主导航条 (`win98-tab-strip` 以外) 的选项卡列表指定 `width: fit-content`，使其收缩到实际选项卡内容的宽度，并添加 `align-items: flex-end` 使得标签底部对齐，还原 Win98 标签行的紧凑感。

```css
/* 修复代码：子页面标签列表尺寸自适应内容宽度 */
:root[data-base46-theme='win98'] [role='tablist'][data-orientation='horizontal']:not(.win98-tab-strip) {
    display: flex;
    width: fit-content;
    max-width: 100%;
    height: auto;
    align-items: flex-end;
}
```

### 问题 3：滚动容器无凹陷边框，裁剪内容容易被误认为布局错误

**文件**: `src/themes/win98.css`

**问题**：包含卡片列表的滚动容器 (`[data-slot='overflow-container']`) 没有明确的边框，滚动视口的边界是不可见的。当顶部卡片被自然滚动裁切一半时，用户会误以为卡片标题被截断是渲染 BUG，而非正常的“在井中滚动”效果。

```css
/* 问题代码：滚动容器未添加任何边框或阴影 */
```

**修复**：为设置页面内的滚动容器添加凹陷的细边框 (`inset 1px`)，并给予 `padding: 6px`，既明确了视口边界，又通过内边距让卡片与边缘保持距离，视觉上构成一个“凹陷井格”，卡片在井内被滚动裁切时呈现出合理的深度感。

```css
/* 修复代码：添加显式的凹陷框架，让滚动视口边界可见 */
:root[data-base46-theme='win98'] .settings-shell [data-slot='overflow-container'] {
    box-shadow:
        inset 1px 1px var(--w98-button-shadow),
        inset -1px -1px var(--w98-button-highlight);
    padding: 6px;
}
```

### 问题 4：Usage 图表使用现代蓝色系配色，缺少 Win98 经典 VGA 调色板氛围

**文件**: `src/themes/win98.css`

**问题**：Usage 统计的图表使用了 Tailwind CSS 的蓝色系透明背景 (`bg-blue-500/20`) 和亮蓝色柱状 (`bg-blue-500`)，以及其他辅助色 (cyan, indigo, violet, fuchsia)，但这些现代色彩与 Win98 的 16 色 VGA 默认调色板格格不入。

```css
/* 问题代码：图表依赖默认的 Tailwind 蓝色系列，无主题覆盖 */
```

**修复**：将图表中的背景蓝色映射为半透明海军蓝 (`rgba(0,0,128,0.22)`)，实心蓝色映射为 `var(--w98-navy)`，青、靛、紫、粉分别映射为墨绿 (`#008080`)、紫色 (`#800080`)、栗色 (`#800000`)、橄榄色 (`#808000`)，完全还原 VGA 经典色盘。

```css
/* 修复代码：用量图表色彩映射到经典 VGA 调色板 */
:root[data-base46-theme='win98'] .settings-shell [class*='bg-blue-500/20'] {
    background-color: rgba(0, 0, 128, 0.22);
}

:root[data-base46-theme='win98'] .settings-shell [class*='bg-blue-500']:not([class*='bg-blue-500/']) {
    background-color: var(--w98-navy);
}

:root[data-base46-theme='win98'] .settings-shell [class*='bg-cyan-500'] {
    background-color: #008080;
}

:root[data-base46-theme='win98'] .settings-shell [class*='bg-indigo-500'] {
    background-color: #800080;
}

:root[data-base46-theme='win98'] .settings-shell [class*='bg-violet-500'] {
    background-color: #800000;
}

:root[data-base46-theme='win98'] .settings-shell [class*='bg-fuchsia-500'] {
    background-color: #808000;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `de9f7f41` | 初步修复设置页面的卡片 GROUP BOX 凹槽样式、子选项卡布局和用量图表配色 |
| `04fc5b61` | 进一步优化边框层级：为嵌套卡片和滚动容器添加凹陷轮廓，防止“框中框”噪音，并让滚动边界可见 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉混乱** | 低 | 卡片堆叠区域出现多层厚重边框，显得杂乱 |
| **可用性轻微下降** | 低 | 子选项卡布局过宽，浪费屏幕空间且不符合经典风格预期 |
| **视觉误导** | 低 | 滚动列表边界缺失，裁切标题被误认为是渲染错误 |
| **风格不一致** | 低 | 用量图表色彩现代，破坏了 Win98 主题的整体沉浸感 |

## 经验教训

### 1. 复古主题设计必须遵循“一帧一层”原则

在为 Win98 等经典风格编写样式时，应严格限制每一层容器的边框等级：顶层使用厚重的沟槽，内层使用细凹陷线，最内层甚至完全省略边框。不加选择地对所有卡片应用同一级浮雕效果，必然产生视觉噪音。

**行动项**: 在主题系统文档中明确“视觉层级”规范，要求新组件设计时提供不同嵌套层级的边框定义。

### 2. 需要根据传统操作系统语法重新诠释现代 UI 组件

现代前端组件 (如选项卡列表、滚动容器) 默认的布局行为 (全宽、无边界) 与经典桌面隐喻冲突。设计主题时，必须主动将这些组件翻译为对应的旧式控件 (标签行、井格视图)，而不仅仅是对现有样式做颜色替换。

**行动项**: 在引入新的 UI 区域时，对 Win98 主题增加视觉验收清单，包含“标签行是否紧凑”、“滚动容器是否有凹陷边界”等检查项。

### 3. 颜色映射需要完整覆盖现有调色板类名

Tailwind 等原子化 CSS 框架使用大量颜色工具类，主题覆盖时不应只处理主色，还要系统性地映射所有可能出现的辅助色类 (如 `cyan`, `indigo`, `violet`, `fuchsia`)，否则部分元素会残留现代感色彩。

**行动项**: 编写脚本扫描项目中用到的所有 Tailwind 颜色类，并在主题 CSS 中逐一提供回退映射或警告。

## 预防措施

### 短期
- [ ] 对 Win98 主题的设置页面进行人工视觉回归测试，覆盖 MCP、插件、用量统计等核心页面
- [ ] 将此次修复作为案例补充到主题开发 Wiki，说明“沟槽”、“凹陷井”、“标签行”的代码模式
- [ ] 审查其他复古主题 (如有) 是否存在类似的层级滥用问题

### 长期
- [ ] 建立多主题的视觉回归截图测试流程，自动对比不同主题下关键页面的渲染结果
- [ ] 在主题层面抽象出“视觉角色”语义 (如 `role="group-box"`, `role="well"`)，由 CSS 根据角色施加对应样式的装饰，而非依赖笨重的页面结构选择器
- [ ] 为 Win98 主题补充 ScrollView / TabList 等组件的专用样式 Hook，使其更容易在其他页面复用

## 相关文档

- `src/themes/win98.css` — 所有 Win98 主题样式，包含卡片 GROUP BOX、子选项卡、滚动容器和图表配色的修复