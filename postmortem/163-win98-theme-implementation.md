# Postmortem: Windows 98 主题实现与修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-163 |
| **严重级别** | P3 - 一般 (UI / 主题布局问题) |
| **影响范围** | 所有启用 Windows 98 主题的用户 |
| **发生时间** | 2026-07-27 02:22 ~ 2026-07-27 03:32 |
| **持续时间** | 约 1 小时 10 分钟 |
| **修复 Commits** | 4 个 |

## 事故描述

在为应用引入完整 Windows 98 经典主题（基于 98.css）的过程中，由于首轮实现仅覆盖了 chrome 的核心视觉改造（窗口控件、标题栏渐变、侧栏等），一些次要页面和交互细节未同步适配，导致在启用该主题时出现一系列 UI 错位与可读性问题，具体表现为：

1. **设置页面导航丢失**：左侧导航栏仍然以传统方式显示，但标题栏已被主题改造，缺少属性页风格的水平选项卡，用户无法切换设置类别。
2. **窗口圆角未消除**：macOS 系统强制给透明标题栏窗口添加圆角，CSS 无法覆盖，导致窗口无法呈现真正的方形直角，主题还原度下降。
3. **Composer 工具栏厚上缘**：内联的垂直调整手柄占据 6px 高度，在浅色 98 主题下形成一条突兀的银灰色带。
4. **标题栏元数据未垂直居中**：线程信息（消息数量、工作区名称）偏上，与标题栏中心线不对齐。
5. **提供商列表徽章文字不可见**：垂直导航栏中的高亮项将全部文字强制为白色，而徽章（如“CUSTOM”）有自己的浅色背景，造成白底白字。

这些问题仅影响选择了 Windows 98 主题的用户，其余主题毫无感知。修复过程通过多次快速迭代，在约一小时内将上述问题全部纠正。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-27 02:22 | 初始 Windows 98 主题实现（chrome 重绘） | `3ba96567` |
| 2026-07-27 02:58 | 修复设置属性页、窗口方形角、composer 手柄 | `90cf1627` |
| 2026-07-27 03:29 | 修复标题栏元数据垂直居中 | `dc2da9f8` |
| 2026-07-27 03:32 | 修复垂直导航栏徽章文字可读性 | `42f0a123` |

## 根因分析

### 问题 1: 设置页面缺少属性页风格导航，且窗口圆角未消除、composer 手柄占位异常

**文件**: `src/pages/SettingsWindow.tsx`, `electron/main.ts`, `src/themes/win98.css`

**问题**：首次主题实现中，设置窗口的左侧导航栏仍按常规样式渲染，未改造成 Windows 98 经典的属性页多行选项卡（tabstrip）。同时，macOS 窗口的原生圆角未在创建时关闭，CSS 无法强制直角；底部的垂直调整手柄以流式布局占据高度，在 98 浅色表面上形成不和谐的银色条带。

```tsx
// 问题代码 — 设置页面无条件渲染左侧导航栏，无 win98 特殊处理
<div className="m-2 w-64 ... h-[calc(100vh-1rem)] ...">
  {/* 导航按钮 */}
  {settingsTabs.map(tab => ...)}
</div>
```

主进程创建窗口时，未根据主题配置关闭圆角：

```typescript
// 问题代码 — 未传递 roundedCorners
mainWindow = new BrowserWindow({
  titleBarStyle: 'hiddenInset',
  // roundedCorners 缺省为 true
});
```

**修复**：
1. 设置页面：使用 `isWin98Theme` 条件隐藏左侧导航栏，改而渲染 Win98 风格的多行选项卡条。选项卡利用 `flex-wrap` 实现换行，激活项加粗并抬高，形成立体凸起效果。
2. 窗口形状：新增 `shouldUseSquareWindowCorners()` 函数，读取数据库中主题配置，若亮/暗主题中任一为 `win98`，则在主窗口和设置窗口中传入 `roundedCorners: false`，彻底消除系统圆角。
3. Composer 手柄：将调整手柄的 CSS 改为绝对定位，覆盖在输入区上方第一行像素位置，保留拖拽功能但不占空间。

```tsx
// 修复代码 — 左侧栏完全隐藏，用 win98-tab-strip 替代
{!isWin98Theme && (
  <div className="...nav sidebar...">...</div>
)}
{isWin98Theme && (
  <div className="win98-tab-strip" role="tablist">
    {settingsTabs.map(tab => (
      <button className="win98-tab ...">{tab.name}</button>
    ))}
  </div>
)}
```

```typescript
// 修复代码 — 创建窗口时根据主题配置关闭圆角
roundedCorners: !shouldUseSquareWindowCorners()
```

```css
/* 修复代码 — 绝对定位调整手柄 */
:root[data-base46-theme='win98'] .composer-shared [class*='cursor-ns-resize'] {
  position: absolute;
  top: 0; left: 0; right: 0; z-index: 10;
}
```

### 问题 2: 标题栏线程元数据垂直位置偏移

**文件**: `src/themes/win98.css`

**问题**：标题栏中的线程元数据（如“3 条消息 · 工作区 · 输出”）被包裹在 `h-[18px]` 的 marquee 容器中，默认顶部对齐，导致 13px 的文字在 28px 高的标题栏中偏上 2.5px，未与栏高中心对齐。

```css
/* 问题代码 — 容器未垂直居中 */
.desktop-title-bar [class*='h-[18px]'] {
  /* 无 flex 布局 */
}
```

**修复**：为该容器添加 `display: flex; align-items: center;`，实现内部内容的垂直居中，经测量文字中心与标题栏中心完全重合（center = 14px）。

```css
/* 修复代码 */
:root[data-base46-theme='win98'] .desktop-title-bar [class*='h-[18px]'] {
  display: flex;
  align-items: center;
}
```

### 问题 3: 垂直导航栏高亮项中的徽章文字不可见

**文件**: `src/themes/win98.css`

**问题**：Win98 主题对垂直导航栏（提供商列表）的激活状态应用了深蓝底色、白色文字样式，该规则使用通配选择器强制所有后代文字为白色，包括带有自身浅色背景的徽章（如“CUSTOM”标签），导致出现白底白字，徽章内容完全不可读。

```css
/* 问题代码 — 强制白色文字覆盖所有子孙元素 */
:root[data-base46-theme='win98'] [role='tab'][data-state='active'] * {
  color: #ffffff;
}
```

**修复**：新增一条更高优先级的规则，让所有携有 `bg-` 类的子孙元素及其内部文字恢复为深蓝色（`var(--w98-navy)`），从而徽章文字恢复对比度。

```css
/* 修复代码 — 徽章及其文字恢复深色 */
:root[data-base46-theme='win98'] [role='tab'][data-state='active'] [class*='bg-'],
:root[data-base46-theme='win98'] [role='tab'][data-state='active'] [class*='bg-'] * {
  color: var(--w98-navy);
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `3ba96567` | 初始 Windows 98 全套 chrome 重绘（窗口控件、标题栏、侧栏等） |
| `90cf1627` | 修复：设置属性页选项卡、方形窗口角、composer 手柄覆盖 |
| `dc2da9f8` | 修复：标题栏线程元数据垂直居中 |
| `42f0a123` | 修复：垂直导航栏高亮徽章文字可读性 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **导航功能缺失** | 中 | 设置页面无水平选项卡，用户无法切换设置类别 |
| **主题还原度下降** | 低 | 窗口圆角未消除，不符合 Windows 98 直角外观 |
| **视觉噪声** | 低 | Composer 上方出现不协调的银灰带 |
| **文本对齐偏差** | 低 | 标题栏信息未居中，视觉不严谨 |
| **文本不可读** | 中 | 提供商徽章白底白字，用户无法识别标签 |

## 经验教训

### 1. 新主题上线前应进行全页面设计审查

本次主题初始实现侧重于主界面 chrome（窗口装饰、侧栏、标题栏），但未逐一遍历所有子页面和特殊 UI 组件，导致设置页等辅助界面出现功能缺失。引入完整皮肤时应制定检查清单，覆盖所有主要路由和交互状态。

**行动项**：制定“主题适配检查表”，包括设置、弹窗、下拉菜单、标签页、状态栏、徽章等常见组件。

### 2. 平台原生样式与 CSS 模拟的边界需明确

macOS 系统窗口圆角无法被 CSS 覆盖，必须在窗口创建时通过 Electron 选项关闭。这提醒我们，当主题试图模拟某个平台的窗口外观时，必须清楚哪些属性由系统控制、哪些由 CSS 控制，并在创建窗口时提前对接。

**行动项**：记录所有受平台控制的窗口属性（圆角、阴影、标题栏高度等），主题实现文档中予以说明。

### 3. 高优先级选择器可能引发意外的样式覆盖

使用 `*` 通配符强制文字颜色虽然简单高效，但极易覆盖后代元素中已定义的独立背景色或文字色，造成不可读。更稳健的做法是仅为无背景文本元素设置颜色，或利用 CSS 变量让局部覆盖。

**行动项**：审查现有主题 CSS 中所有 `*` 颜色重写规则，评估是否可能意外影响交互组件，必要时改为更具体的选择器。

## 预防措施

### 短期
- [ ] 为所有主题创建视觉回归测试截图，覆盖设置、弹窗、标签页、徽章等关键组件。
- [ ] 添加 lint 规则，禁止在主题 CSS 中使用无范围限制的 `color: #fff` 等绝对颜色覆盖。

### 长期
- [ ] 建立主题开发文档，明确窗口系统选项（`roundedCorners`、`titleBarStyle` 等）与 CSS 的职责边界。
- [ ] 实现主题预览工具，在 PR 阶段自动生成所有页面的主题截图，供审查对比。
- [ ] 将 `shouldUseSquareWindowCorners` 等平台适配逻辑抽象为通用主题配置模块，支持未来更多复古主题。

## 相关文档

- `electron/main.ts` - 窗口创建逻辑，添加圆角控制与 traffic light 隐藏 IPC。
- `electron/preload.ts` - 暴露 `setTrafficLightsVisible` 方法到渲染进程。
- `src/pages/SettingsWindow.tsx` - 设置页面，win98 主题下渲染属性页选项卡。
- `src/components/TitleBar.tsx` - 标题栏，挂载 Win98 窗口控件与固定标题。
- `src/components/Win98WindowControls.tsx` - Win98 风格的最小化/最大化/关闭按钮。
- `src/components/Layout.tsx` - 主布局，win98 下取消内容区左侧 10px 间距。
- `src/components/PersistentSidebar.tsx` - 侧栏，win98 下使用方形裁剪。
- `src/themes/win98.css` - 主体 CSS，包含所有主题样式及修复。
- `src/hooks/useIsWin98Theme.ts` - 主题激活判断 hook。