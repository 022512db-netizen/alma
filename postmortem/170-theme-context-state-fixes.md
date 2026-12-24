# Postmortem: 主题上下文状态与闪屏修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-170 |
| **严重级别** | P2 - 中等 (用户体验缺陷) |
| **影响范围** | 所有在设置窗口打开、应用启动或主题切换期间看到主题闪烁或错误样式的用户 |
| **发生时间** | 2026-07-28 ~ 2026-07-28 |
| **持续时间** | 约 26 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

在应用的设置窗口和主窗口启动过程中，用户会观察到明显的主题闪烁：窗口先短暂显示默认 Chrome 风格的主题结构，随后才“跳变”为保存的 win98 主题。具体表现为：

1. **设置窗口打开闪屏**：每次打开设置窗口（`settings.html`）时，页面首先以默认主题的布局结构（无 `data-base46-theme` 属性）渲染，随后才应用 win98 等自定义结构主题，导致可见的结构性突变。
2. **主题初始化覆盖**：在应用启动或设置加载完成前，`ThemeContext` 的副作用会错误地清除 FOUC（无样式内容闪烁）引导脚本已经设置好的主题属性和 CSS 变量，将主题重置为系统默认模式，直至异步设置数据返回后才重新应用，造成二次闪烁。

这一问题破坏了应用的视觉连贯性，给用户带来不稳定、未经打磨的产品印象，但未涉及数据丢失、安全或功能废止等更高优先级的风险。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-28 17:20 | 修复设置窗口打开时丢失 `data-base46-theme` 属性导致的闪屏 | `4cc0095b` |
| 2026-07-28 17:46 | 修复 ThemeProvider 在设置加载前错误覆盖引导主题 | `d1212e6f` |

## 根因分析

### 问题 1: 设置窗口缺少结构主题属性重放，导致首次绘制结构闪屏

**文件**: `index.html`, `settings.html`, `src/contexts/ThemeContext.tsx`

**问题**：  
FOUC 防护内联脚本会在页面渲染前，从 `localStorage` 的外观缓存中恢复主题模式（`mode`）、密度（`density`）和 CSS 变量（`vars`），以保证首帧就使用正确的主题。然而，win98 等结构主题的所有样式规则均依赖于根元素上的 `data-base46-theme` 属性。该属性虽然被应用在主窗口的 ThemeProvider 中，但设置窗口的 HTML 中**未曾回放**该属性，且外观缓存的保存逻辑中也**未包含**该属性的值。因此，设置窗口的首次绘制使用的是默认主题布局，React 挂载后才添加上正确的属性，导致画面从“默认主题结构 + 正确色板”突变为“win98 结构 + 正确色板”，形成明显闪烁。

```html
<!-- 问题代码 - index.html 和 settings.html 中的 FOUC 引导脚本 -->
if (cache.density) root.setAttribute('data-ui-density', cache.density);
// 缺少 base46Theme 的恢复
if (cache.vars) {
    for (var key in cache.vars) {
        if (Object.prototype.hasOwnProperty.call(cache.vars, key)) {
            root.style.setProperty(key, cache.vars[key]);
        }
    }
}
```

```typescript
// 问题代码 - ThemeProvider 中的外观缓存保存逻辑
const payload = {
    mode: effectiveTheme,
    density: settings.ui?.density ?? UI_DENSITY_DEFAULT,
    fontFamily: root.style.fontFamily || fontFamily || '',
    // 未保存 base46Theme
    vars,
};
window.localStorage.setItem(APPEARANCE_CACHE_KEY, JSON.stringify(payload));
```

**修复**：  
在两处 HTML 内联脚本中都加入了对 `cache.base46Theme` 的处理：若存在则设置 `data-base46-theme` 属性，否则移除。同时在 ThemeProvider 保存外观缓存时，读取当前根节点的 `data-base46-theme` 属性并存入缓存对象，使得任何后继窗口都能无闪烁地恢复结构主题。

```html
<!-- 修复代码 - 添加 base46Theme 回放 -->
if (cache.base46Theme) {
    root.setAttribute('data-base46-theme', cache.base46Theme);
} else {
    root.removeAttribute('data-base46-theme');
}
```

```typescript
// 修复代码 - 保存 base46Theme 到缓存
const payload = {
    mode: effectiveTheme,
    density: settings.ui?.density ?? UI_DENSITY_DEFAULT,
    fontFamily: root.style.fontFamily || fontFamily || '',
    base46Theme: root.getAttribute('data-base46-theme') || '', // 新增
    vars,
};
window.localStorage.setItem(APPEARANCE_CACHE_KEY, JSON.stringify(payload));
```

### 问题 2: ThemeProvider 未等待设置加载即执行主题副作用，覆盖引导主题

**文件**: `src/contexts/ThemeContext.tsx`

**问题**：  
`ThemeContext` 组件挂载时会立即运行两个副作用：一个负责切换根元素的亮/暗主题类，另一个调用 `applyBase46Theme` 应用基础主题。此时，`settings` 对象通常为 `undefined`（因为异步拉取尚未完成），导致 `theme` 回落到 `'system'`，而 `applyBase46Theme(null)` 会清除现有的 `data-base46-theme` 属性和相关的 CSS 变量。这恰好覆盖了在首帧之前由 FOUC 引导脚本设置好的正确主题（包括从缓存中恢复的结构主题属性），随即触发一次“默认 Chrome 外观”的闪烁，直到设置加载完成并重新应用正确主题为止。

```typescript
// 问题代码 - 副作用未考虑 settings 加载状态
useEffect(() => {
    const root = document.documentElement;
    root.classList.remove('light', 'dark');
    root.classList.add(effectiveTheme);
}, [effectiveTheme]);

useEffect(() => {
    const darkTheme = settings?.themeConfig?.darkTheme;
    const lightTheme = settings?.themeConfig?.lightTheme;
    const themeName = effectiveTheme === 'dark' ? darkTheme : lightTheme;
    applyBase46Theme(themeName ?? null);
}, [effectiveTheme, settings?.themeConfig?.darkTheme, settings?.themeConfig?.lightTheme, customThemes]);
```

**修复**：  
引入 `settingsLoaded` 标志（`!!settings`），并在上述两个副作用开头增加前置守卫：若 `!settingsLoaded` 则直接 `return`，阻止在设置未就绪时执行任何主题变更逻辑。同时将 `settingsLoaded` 加入依赖数组，确保一旦设置从 `undefined` 转为真实对象，副作用能重新执行并应用正确的主题。这样，FOUC 引导脚本设置的主题就能够在 React 接管之前保持不变，直到真正的用户设置被完全加载后才进行无缝切换。

```typescript
// 修复代码 - 等待 settings 加载完毕
const settingsLoaded = !!settings;

useEffect(() => {
    if (!settingsLoaded) return;
    const root = document.documentElement;
    root.classList.remove('light', 'dark');
    root.classList.add(effectiveTheme);
}, [settingsLoaded, effectiveTheme]);

useEffect(() => {
    if (!settingsLoaded) return;
    const darkTheme = settings?.themeConfig?.darkTheme;
    const lightTheme = settings?.themeConfig?.lightTheme;
    const themeName = effectiveTheme === 'dark' ? darkTheme : lightTheme;
    applyBase46Theme(themeName ?? null);
}, [settingsLoaded, effectiveTheme, settings?.themeConfig?.darkTheme, settings?.themeConfig?.lightTheme, customThemes]);
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始主题缓存实现 | 外观快照未包含 `data-base46-theme` 结构主题标识 |
| 初始 ThemeContext 实现 | 副作用未防御设置未加载状态，在引导阶段清除了 FOUC 设置 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `4cc0095b` | 在 HTML FOUC 引导脚本及外观缓存中加入 `data-base46-theme` 属性的回放与保存 |
| `d1212e6f` | 在 ThemeProvider 副作用中增加 `settingsLoaded` 守卫，阻止设置加载前覆盖引导主题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉闪烁** | 中 | 设置窗口打开或应用启动时出现明显的主题结构闪烁，从默认样式跳变至 win98 等自定义主题 |
| **用户困惑** | 中 | 短暂的不一致外观会让用户以为应用状态不稳定或出错 |
| **视觉体验受损** | 低 | 每次切换或打开窗口时的不一致感降低了产品整体的精致感 |

## 经验教训

### 1. FOUC 防护必须是完整的端到端覆盖

仅仅保存模式与变量不足以复原所有主题特征，任何通过根属性控制的样式切换（如 `data-base46-theme`）都必须纳入快照并在引导阶段精确重放。否则会在多个入口点（主窗口、设置窗口等）产生视觉断裂。

**行动项**: 审查所有依赖根元素属性的主题及布局规则，并将它们统一纳入外观缓存协议，添加缺失项时同步更新所有 HTML 入口文件。

### 2. 异步状态下的副作用必须保持“无破坏性”

当上下文数据（如 `settings`）尚未可用时，任何具有销毁性质的副作用（如清除属性、重置类）都会覆盖掉已通过同步手段精心建立的初始状态，导致不必要的重绘和闪烁。副作用应遵循“先确认可用，再执行变更”的安全模式。

**行动项**: 对项目中所有 `useEffect` 进行审计，确保它们在其依赖的异步状态未就绪时不会执行破坏性操作；推广类似 `settingsLoaded` 的守卫模式。

### 3. 缓存与运行时状态的同步路径必须单一可靠

`data-base46-theme` 属性在运行时由 `ThemeContext` 设置，但缓存写入却未包含该值，两者脱节导致新建窗口无法复现当前状态。运行时状态、缓存快照、引导脚本三者必须保持严格的匹配关系。

**行动项**: 建立外观状态统一管理模块，所有读写主题属性的操作都必须通过该模块，杜绝直接操作 DOM 或手动拼接缓存对象。

## 预防措施

### 短期
- [ ] 为所有 HTML 入口文件补充 FOUC 引导测试，确保 `mode`、`density`、`base46Theme`、`vars` 等关键属性均能正确回放
- [ ] 增加集成测试：模拟设置未加载时挂载 ThemeProvider，验证 DOM 属性和类未被意外修改
- [ ] 编写 E2E 测试：分别在设置窗口和主窗口启动场景中，使用截图对比或 DOM 断言验证无主题闪烁

### 长期
- [ ] 抽象统一的“视觉状态快照”管理器，负责收集、存储、恢复所有与外观相关的根属性与变量，避免散落的缓存逻辑
- [ ] 引入 React 的 Suspense 或初始化加载边界，确保在设置完全加载前不挂载会产生副作用的上下文提供者
- [ ] 实施持续的性能与视觉回归测试，对首屏渲染进行逐帧分析，自动捕捉异常的主题跳变

## 相关文档

- `index.html` - 主窗口 FOUC 防护引导脚本，补充 base46Theme 回放
- `settings.html` - 设置窗口引导脚本，同补 base46Theme 回放
- `src/contexts/ThemeContext.tsx` - 核心主题上下文，包含设置加载守卫及缓存保存逻辑