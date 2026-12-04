# Postmortem: Longhorn主题视觉修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-181 |
| **严重级别** | P3 - 一般 (用户体验与视觉一致性问题) |
| **影响范围** | 所有使用 Longhorn (Plex) 主题的用户 |
| **发生时间** | 2026-07-31 01:03 ~ 2026-07-31 01:16 |
| **持续时间** | 约 13 分钟 (两个修复提交之间，问题本身已存在一段时间) |
| **修复 Commits** | 2 个 |

## 事故描述

Longhorn (Plex) 主题在上线后出现了两处明显的视觉回归，严重影响了界面的可发现性和整体一致性：

1. **交互状态不可见**：由于 Longhorn 主题将 `muted` 颜色映射为纯白色，与页面的白色背景完全一致，导致大量依赖 `hover:bg-muted`、`focus:bg-muted`、`data-[state=open]:bg-muted` 的组件在悬停、聚焦或打开状态下完全没有任何视觉反馈。受影响的区域包括模型选择器下拉行、输出列表项、命令面板（cmdk）选项等。用户完全无法感知交互目标的位置和状态。

2. **输入框双重边框**：Composer 容器 (`well`) 本身已经绘制了一条边框，而内部的 `textarea` 元素又单独绘制了自己的边框，导致输入区域出现两条并行的边框线，严重破坏了 Longhorn 主题应有的简洁单边框设计。

3. **窗口控件样式偏离设计规范**：实际渲染的窗口控制按钮（最小化、最大化、关闭）与 Plex 参考截图不符。修复前关闭按钮为红色填充，其他按钮为蓝色渐变，而参考设计中三个按钮应完全一致：均为磨砂白色小方块，搭配蓝色细边框和蓝色符号（关闭为蓝色叉号而非红色）。

该问题由主题迁移过程中继承自 XP 主题的样式未针对 Longhorn 的浅色调调校，以及新引入的 Composer 组件未正确覆盖内部文本域样式导致。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-31 01:03 | 修复 Composer 双重边框及窗口控件样式匹配问题 | `0860ded4` |
| 2026-07-31 01:16 | 从 XP 主题移植隐藏式悬停色修复，解决白色背景上悬停状态消失问题 | `b9b3c295` |

## 根因分析

### 问题 1: 白色调色板导致交互状态彻底消失

**文件**: `src/themes/longhorn.css`

**问题**：Longhorn 主题的调色板将 `muted` 语义色映射为白色 (`#ffffff`)，与界面中大量使用的白色面板背景完全一致。而多个通用组件（如模型选择器、输出列表、命令面板）使用 `hover:bg-muted` 等基于 `muted` 的类别来提供交互反馈。在白色背景上绘制白色背景，用户看到的是一片空白，导致 UI 失去可发现性。

```css
/* 问题代码 — 未定义针对 muted 背景的特殊覆盖，导致 hover:bg-muted
   在 Longhorn 的白色面板上渲染为白色，完全不可见 */ 
/* 以下为缺失的规则，造成悬停状态消失 */
```

**修复**：从 XP 主题移植了“隐形 muted 解毒剂”策略——针对所有依赖 `bg-muted` 的悬停、聚焦、展开状态使用一层浅浅的 Plex 蓝半透明覆盖 (`rgba(134, 178, 227, 0.22)`)，既保持了主题的浅色调，又提供了清晰的交互指示。同时对命令面板选中项、`cursor-pointer` 包裹下的静态半透明背景面也一并处理。

```css
/* 修复代码 — 添加针对 hover/focus/state 背景的淡蓝色覆盖 */
:root[data-base46-theme='longhorn'] [class*='hover:bg-muted']:hover,
:root[data-base46-theme='longhorn'] [class*='focus:bg-muted']:focus,
:root[data-base46-theme='longhorn'] [class*='data-[state=open]:bg-muted'][data-state='open'] {
    background-color: rgba(134, 178, 227, 0.22);
}

:root[data-base46-theme='longhorn'] [data-slot='command-item'][data-selected='true'],
:root[data-base46-theme='longhorn'] [data-slot='command-item'][aria-selected='true'],
:root[data-base46-theme='longhorn'] [data-slot='command-item']:hover,
:root[data-base46-theme='longhorn'] [class*='cursor-pointer'] > [class*='bg-muted/50'],
:root[data-base46-theme='longhorn'] [class*='cursor-pointer'] > [class*='bg-muted/60'] {
    background-color: rgba(134, 178, 227, 0.22);
}
```

### 问题 2: Composer 双重边框与窗口控件样式不符

**文件**: `src/themes/longhorn.css`

**问题 a – 双重边框**  
Composer 外层容器已经应用了圆角边框，但内部 `<textarea>` 元素仍然保留了自身的边框和阴影，导致出现两条边框线。XP 主题曾通过专门豁免 textarea 的规则解决了此问题，但 Longhorn 主题在迁移时遗漏了该覆盖。

**问题 b – 窗口控件**  
原来的窗口按钮样式使用了蓝色渐变和红色关闭按钮，与 Plex 参考设计的三块统一磨砂白色方块的规范不一致。关闭按钮应为蓝色叉号，而非红色背景。

```css
/* 问题代码 — 窗口控件旧样式 */
:root[data-base46-theme='longhorn'] .win98-window-controls button {
    background: linear-gradient(180deg, #cfe3fb, #8db9ef 45%, #70a5e8);
    border: 1px solid rgba(255, 255, 255, 0.75);
    box-shadow: inset 0 1px rgba(255, 255, 255, 0.6);
    color: #ffffff;
}
:root[data-base46-theme='longhorn'] .win98-window-controls .win98-close {
    background: linear-gradient(180deg, #f4b3ab, #e06355 45%, #c94437);
}
/* textarea 未去除边框，导致双重边框 */
```

**修复**：  
- 窗口控件全部改为白色到极浅蓝的渐变，边框改为蓝色细线，字形色改为蓝色，并统一关闭按钮样式，移除红色填充。hover 和 active 状态也调整为柔和的发光和内阴影，去除了之前的高亮和变暗滤镜。  
- 添加对 `.composer-shared [data-slot='textarea']` 的规则，移除边框、阴影并设置背景透明，实现“一个区域、一条边框”。

```css
/* 修复代码 — 窗口控件新样式 (统一磨砂白) */
:root[data-base46-theme='longhorn'] .win98-window-controls button {
    background: linear-gradient(180deg, #ffffff, #e7eefb 60%, #d8e4f8);
    border: 1px solid #7e9cc9;
    box-shadow: inset 0 1px #ffffff;
    color: #3b6db8;
}
:root[data-base46-theme='longhorn'] .win98-window-controls .win98-close {
    background: linear-gradient(180deg, #ffffff, #e7eefb 60%, #d8e4f8);
}

/* 修复代码 — 消除 textarea 双重边框 */
:root[data-base46-theme='longhorn'] .composer-shared [data-slot='textarea'] {
    border: none;
    box-shadow: none;
    background: transparent;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b9b3c295` | 从 XP 主题移植隐形 muted 悬停色覆写，修复白色背景上交互状态消失 |
| `0860ded4` | 修复 Composer 双重边框；按照 Plex 参考截图重绘窗口控件 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **可发现性丧失** | 中 | 模型选择器、输出列表、命令面板等组件的悬停/选中状态完全不可见，用户无法定位交互元素 |
| **视觉干扰** | 低 | Composer 区域出现两条重叠的边框，破坏界面简洁性 |
| **品牌一致性偏差** | 低 | 窗口关闭按钮显示为红色，与 Plex 设计规范的蓝色不符 |
| **模糊状态下的可读性** | 低 | 窗口失焦时按钮饱和度和不透明度设置不合理，可能导致指示不清 |

## 经验教训

### 1. 浅色主题需主动检查 muted 颜色的可分辨性

当主题将 `muted` 等语义色映射为与背景色相同的颜色时，所有依赖这些语义色的交互状态都会消失。必须为这些全局状态类编写专门的颜色覆盖，而不能单纯依赖语义映射。

**行动项**: 在主题开发 checklist 中加入“浅色主题交互状态可见性验证”，确保 `hover:bg-muted`、`focus:bg-muted` 等在所有面板上均有可感知的反馈。

### 2. 组件嵌套样式需显式隔离

通用组件（如 Composer）可能包含内部子组件自身的边框、阴影样式。外层容器定义主题边框后，必须显式移除内部同类样式，否则会出现双重边框或视觉噪点。从其他主题（如 XP）移植组件适配规则时，应同时复制对应的“豁免”规则。

**行动项**: 对 Composer 及类似复合组件建立“单一装饰源”原则的 Stylelint 规则或代码审查清单，防止内层元素重复绘制边框/阴影。

### 3. 参考截图必须精确匹配

UI 控件（尤其是窗口按钮）的设计规范应通过精确的 CSS 数值（颜色、渐变、阴影）来固化，而非依赖开发者对“磨砂白/蓝色调”的口头描述。主题迁移时若仅凭记忆调整样式，极易出现偏离。

**行动项**: 为每个主题建立包含精确色值、渐变、阴影参数的风格指南文档，并在 PR 中关联对比截图。

## 预防措施

### 短期
- [ ] 对所有现有主题执行“白色背景 + muted 交互状态”自动化截图对比，找出类似不可见问题
- [ ] 检查所有复合输入组件（如 Composer）是否存在双层边框或阴影
- [ ] 更新主题开发文档，明确 P3 级别视觉问题的验收标准

### 长期
- [ ] 在 CI 中集成视觉回归测试，针对关键交互状态生成截图并自动对比基线
- [ ] 建立主题变量覆盖的自动化审计：当 `muted` 与 `background` 对比度不足时发出警告
- [ ] 将窗口控件、Composer 等关键区域封装为受主题限定的独立组件，缩减主题 CSS 覆盖的广度，降低回归风险

## 相关文档

- `src/themes/longhorn.css` — Longhorn 主题样式表，本次所有修复均发生于此文件