# Postmortem: Win98 主题视觉优化

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-176 |
| **严重级别** | P3 - 轻微 (视觉体验问题) |
| **影响范围** | 所有启用 Win98 主题像素字体模式的用户 |
| **发生时间** | 2026-07-30 00:57 ~ 2026-07-30 02:30 |
| **持续时间** | 约 1 小时 33 分钟 |
| **修复 Commits** | 5 个 |

## 事故描述

Win98 主题在引入 `38e1f89f` 原生像素字体与切换开关后，暴露了一系列长期存在的视觉缺陷，并引入了新的渲染问题：

1. **像素字体严重模糊**：大量文本元素（共 69 个）使用 16px 位图字体却被缩放至 9–13px 渲染，导致笔画粗细不均，呈现“虚”和“糊”的效果。根本原因在于 MS Sans Serif 是 11px 设计，却被用在 12px 网格上；同时代码中遍布 `text-[12.5px]`、`text-[11px]` 等任意值，从未被标准工具类 `.text-sm` 等捕获，使位图字体离开了原生像素网格。
2. **阅读网格尺寸争议**：最初将正文（.text-ui-base、.text-sm 等）强制放在 16px 网格上，导致中文阅读体验不佳（16px 相对于应用默认 13px 偏大）。经过一轮调整又误将聊天气泡放回 16px，最终决定全界面统一回退至 12px 紧凑网格。
3. **聊天气泡凹陷边框 (sunken bevel) 消失**：用户发送消息后，入场动画的 `fill-mode: both` 将 `box-shadow: transparent` 永久固定在元素上，覆盖了 Win98 主题提供的凹陷边框，直到切换线程强制重新挂载组件才会恢复。
4. **计数徽章文字缩放失真**：原先强制使用 8px 字体导致从 12px 网格缩放，引入专用 10px 像素字体解决。

这是一个涉及**视觉一致性与主题完整性**的低等级但大面积影响的问题，用户始终面对模糊的 UI 文本、错误的消息气泡样式和不匹配的字体大小。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 07-30 00:57 | **初始提交**：引入原生像素字体与默认开启的切换开关；替换字体文件 | `38e1f89f` |
| 07-30 01:24 | **主修复**：将所有文本精确对齐到原生像素网格，消除模糊 | `4d96ed63` |
| 07-30 01:30 | **调整阅读网格**：将正文网格从 16px 下调至 12px | `0bd827bc` |
| 07-30 01:54 | **聊天气泡回退**：确保聊天气泡也回到 12px 网格，统一密度 | `31d149b7` |
| 07-30 02:30 | **修复气泡凹陷**：禁用不兼容的入场动画，恢复 sunken bevel | `a0835bc2` |

## 根因分析

### 问题 1：位图字体跨网格渲染导致全界面文本模糊

**文件**: `src/themes/win98.css`

**问题**：像素字体（如 ChillBitmap 16px、Fusion Pixel 12px）只有在 **原生尺寸** 下才是无抗锯齿的利落效果。但应用内大量使用 `text-[12.5px]`、`text-[11px]` 等任意值，这些值从未被 `.text-sm`、`.text-base` 等标准工具类覆盖。16px 的位图被缩放到 13px 或 12.5px 时，某些笔画行会重复，某些不会，呈现出“糊成一团”的廉价效果。

```css
/* 问题代码 — 仅覆盖标准 Tailwind 工具类，遗漏所有任意值 */
:root[data-base46-theme='win98']:not([data-win98-pixel-font='off']) .text-xs,
:root[data-base46-theme='win98']:not([data-win98-pixel-font='off']) .text-sm,
:root[data-base46-theme='win98']:not([data-win98-pixel-font='off']) .text-base,
:root[data-base46-theme='win98']:not([data-win98-pixel-font='off']) .text-lg {
    font-family: 'ChillBitmap 16px', 'Ark Pixel 16px', 'Fusion Pixel 12px', Tahoma, sans-serif;
    font-size: 16px;
    line-height: 20px;
}
```

**修复**：为每一个在代码库中实际出现的任意文本值（通过 `grep -rhoE "text-\[[0-9.]+(px|rem|em)\]" src/` 收集）添加强制规则，按照其真实尺寸分配到 12px 或 16px 原生网格上。例如，所有 ≤13px 的任意值统一使用 12px Fusion Pixel，14px/15px 使用 16px ChillBitmap，24px 使用 2×12px，28px 使用 2×16px。

```css
/* 修复代码 — 覆盖所有任意文本值，精确对齐原生网格 */
:root[data-base46-theme='win98']:not([data-win98-pixel-font='off']) [class*='text-[8px]'],
:root[data-base46-theme='win98']:not([data-win98-pixel-font='off']) [class*='text-[9px]'],
/* ... 中间省略所有 10px, 10.5px, 11px, 12px, 12.5px, 13px ... */
:root[data-base46-theme='win98']:not([data-win98-pixel-font='off']) [class*='text-[0.8125rem]'] {
    font-family: 'Fusion Pixel 12px', 'Pixelated MS Sans Serif', Tahoma, sans-serif;
    font-size: 12px;
}

:root[data-base46-theme='win98']:not([data-win98-pixel-font='off']) [class*='text-[14px]'],
:root[data-base46-theme='win98']:not([data-win98-pixel-font='off']) [class*='text-[15px]'] {
    font-family: 'ChillBitmap 16px', 'Ark Pixel 16px', 'Fusion Pixel 12px', Tahoma, sans-serif;
    font-size: 16px;
}
```

**额外修复**：Tailwind 的 `!text-xs` 等 `!important` 工具类声明在 `@layer utilities` 内部，非层叠 `!important` 会输给层叠内的 `!important` 声明（层叠反转），因此必须在更早的 `@layer theme` 中显式覆盖。

```css
@layer theme {
    :root[data-base46-theme='win98']:not([data-win98-pixel-font='off']) .\!text-xs {
        font-size: 12px !important;
    }
}
```

---

### 问题 2：阅读网格大小反复调整导致文本密度不统一

**文件**: `src/themes/win98.css`

**问题**：最初设计将正文强制放在 16px 像素网格上，但应用基准为 13px，16px CJK 像素字在 12px 基准的环境中显得过大（“又大又丑”）。随后的修复错误地将聊天气泡又改回 16px，导致阅读区域和 chrome 区域出现双密度，视觉割裂。

```css
/* 问题代码 — 正文 16px 阅读网格过大 */
:root[data-base46-theme='win98']:not([data-win98-pixel-font='off']) body {
    font-family: 'ChillBitmap 16px', 'Ark Pixel 16px', 'Fusion Pixel 12px', Tahoma, sans-serif;
    font-size: 16px;
    line-height: 20px;
}
```

**修复**：统一将所有 body、text-sm/base/lg、text-ui-base（聊天气泡正文）全部落在 12px Fusion Pixel 网格上，标题（h1-h3）落在 24px（2×12px）上。未使用 16px 除少数标注（如 14px/15px 显式元素）外，达到 116 个可见文本元素零脱离网格。

```css
/* 修复代码 — 12px 统一阅读网格 */
:root[data-base46-theme='win98']:not([data-win98-pixel-font='off']) body {
    font-family: 'Fusion Pixel 12px', 'Pixelated MS Sans Serif', Tahoma, sans-serif;
    font-size: 12px;
    line-height: 16px;
}
```

---

### 问题 3：用户消息气泡的凹陷边框 (sunken bevel) 在发送后立即消失

**文件**: `src/index.css`, `src/themes/win98.css`

**问题**：用户消息入场动画 `userMessageFloatIn` 设置了 `animation-fill-mode: both`，且最终关键帧（100%）显式定义了 `box-shadow: 0 0 0 rgba(0, 0, 0, 0)`（透明）。动画结束后，`fill-mode: both` 永久保留该透明值，覆盖了 Win98 主题通过 `.message-user-entry` 设置的 `box-shadow: var(--w98-border-field)`（凹陷内边框）。除非切换线程导致元素卸载重新挂载（此时无动画），否则永远不会显示。

```css
/* 问题代码 — 动画最终关键帧硬编码透明阴影 */
100% {
    opacity: 1;
    transform: translate3d(0, 0, 0) scale(1);
    box-shadow: 0 0 0 rgba(0, 0, 0, 0);
}
```

**修复 1 (index.css)**：从最终关键帧中移除 `box-shadow` 属性。属性缺失时，动画结束后控制权交还给基础样式，使主题自定义的阴影能正常显示。

```css
100% {
    opacity: 1;
    transform: translate3d(0, 0, 0) scale(1);
    /* 不再声明 box-shadow，让底下的主题样式获胜 */
}
```

**修复 2 (win98.css)**：在 Win98 主题下完全禁用浮入动画和附加的伪元素光泽动画。Windows 98 的 UI 特性是静态出现，不需要浮入效果。

```css
:root[data-base46-theme='win98'] .message-user-entry {
    animation: none;
}
:root[data-base46-theme='win98'] .message-user-entry::after {
    content: none;
    animation: none;
}
```

---

### 问题 4：小尺寸徽章数字因整数缩放导致模糊

**文件**: `src/themes/win98.css`

**问题**：计数徽章（badge）原先固定使用 8px 字体，但所有可用的像素字体最小为 10px（Ark Pixel 10px）或 12px（Fusion Pixel）。8px 将 12px 像素字缩放至 0.66×，产生严重失真。

```css
/* 问题代码 */
.mini-badge {
    font-size: 8px !important;
}
```

**修复**：引入 Ark Pixel 10px 仅包含 ASCII 字符的字子集 (2KB woff2)，专门用于徽章数字，并将字体大小改为 10px。

```css
/* 修复代码 */
.mini-badge {
    font-family: 'Ark Pixel 10px', 'Fusion Pixel 12px', Tahoma, sans-serif;
    font-size: 10px !important;
}
```

---

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始像素字体实现 (`38e1f89f`) | 未覆盖任意文本值，导致大量元素离开原生网格；引入 MS Sans Serif 12px 缩放 |
| 入场动画 (`index.css`) | 最终关键帧硬编码透明阴影 + fill-mode both，长期抑制主题样式 |
| 阅读网格反复 | 初始选择 16px 网格未考虑到中文环境下的可读性 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `38e1f89f` | 引入原生像素字体，添加默认开启的切换开关，引入 Ark Pixel 16px 与 Unifont CJK，修复 MS Sans Serif 缩放模糊 |
| `4d96ed63` | **主修复**：将全部 112 个可见文本元素对齐到原生像素网格，消除一切模糊和抗锯齿 |
| `0bd827bc` | 将阅读网格从 16px 下调至 12px，使中文像素字体密度合理 |
| `31d149b7` | 确保聊天气泡一致使用 12px 网格，统一视觉密度 |
| `a0835bc2` | 禁用不兼容的用户气泡入场动画，从动画中移除硬编码阴影，恢复凹陷效果 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **字体模糊** | 高 | 大量文本元素因缩放出现笔画粗细不均，阅读困难 |
| **视觉风格破损** | 中 | 用户发送消息后气泡缺少 Win98 经典凹陷边框，直到切换线程才恢复 |
| **密度不一致** | 中 | 聊天气泡与 chrome 区域字体大小不统一，界面混乱 |
| **徽章模糊** | 低 | 未读计数数字因缩放失真 |
| **用户偏好缺失** | 低 | 初始缺少像素字体开关，无法回退至抗锯齿模式 |

## 经验教训

### 1. 位图字体必须严格原生尺寸渲染

位图字体的每个像素点都针对特定字号设计，任何非整数缩放都将导致笔画失真。在主题实现中，必须：
- 彻底覆盖所有可能的文本尺寸声明，包括任意值、响应式变体、`!important` 修饰。
- 使用构建工具静态分析收集所有使用的 `text-[*]` 值，生成对应规则。
- 不能依赖标准 Tailwind 工具类捕获所有实例，因为应用可能直接使用任意值。

**行动项**：添加 CSS 审查脚本，检查像素字体主题下是否存在任何非原生尺寸的文本声明。

### 2. CSS 动画的 `fill-mode: both` 可永久抑制基础样式

当动画的关键帧显式设置了与基础样式冲突的属性，且 fill-mode 为 `both` 或 `forwards` 时，动画结束后该属性将永久保持关键帧中的值，覆盖正常的层叠。这在带有主题的系统中尤其危险，因为基础样式可能来自全局主题变量。修复方法包括：
- 避免在最终关键帧中声明需要恢复至基础值的属性。
- 如果动画与特定主题不兼容，在该主题中明确禁用动画。

**行动项**：审查所有使用 `animation-fill-mode: both` 的入场动画，确保最终关键帧不包含可能被主题覆盖的视觉属性（如 `box-shadow`、`background` 等）。

### 3. 主题的默认参数选择必须考虑实际阅读场景

16px CJK 像素字在 2026 年的应用中获得大量反馈“过大”，说明仅仅复制历史规格（Chinese Win98 确实使用 16px 宋体）并不等于好的现代体验。阅读密度应当与整个应用的基准（13px）接近，而非追求纯粹的考古学还原。

**行动项**：视觉主题的新功能在上线前应进行小范围用户测试，收集可读性反馈。

## 预防措施

### 短期
- [ ] 对启用像素字体的 Win98 主题进行全页面截图回归，确保无模糊文本
- [ ] 审查所有自定义入场动画与主题样式的兼容性
- [ ] 将主题样式中的任意值收集逻辑编写为自动化脚本，集成至构建流程

### 长期
- [ ] 建立主题开发指南，明确位图字体使用规范、动画兼容要求、网格对齐策略
- [ ] 引入视觉回归测试工具（如 Percy 或 Chromatic），在每次主题变更时自动对比像素差异
- [ ] 提供主题预览的放大镜工具，便于开发人员检查字体渲染的像素对齐情况

## 相关文档

- `src/themes/win98.css` - Win98 主题核心样式表，包含所有网格对齐、字体家庭和动画覆盖规则
- `src/index.css` - 全局样式，包含消息入场动画定义
- `src/themes/fonts/ark-pixel-10px-ascii.woff2` - 新增的 10px ASCII 位图字体，用于计数徽章
- `src/themes/fonts/ARK-PIXEL-OFL.txt` - Ark Pixel 字体开源许可证
- `src/themes/fonts/ark-pixel-16px-zh_cn.woff2` - Ark Pixel 16px 中文字体
- `src/themes/fonts/unifont-cjk-16px.woff2` - GNU Unifont CJK 子集
- `src/components/settings/ThemeSettings.tsx` - 设置界面，新增像素字体开关
- `src/contexts/ThemeContext.tsx` - 主题上下文，管理 `data-win98-pixel-font` 属性与缓存
- `src/locales/zh.json`, `en.json`, `ja.json` - 国际化文案，新增开关的翻译
- `index.html`, `settings.html` - FOUC 引导脚本，确保切换后无闪烁