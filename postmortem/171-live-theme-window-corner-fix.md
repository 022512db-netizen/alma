# Postmortem: 动态主题切换窗口形状修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-171 |
| **严重级别** | P2 - 中等 (用户体验与快捷键失效) |
| **影响范围** | 所有在 macOS 上使用 win98 主题或在不同主题间动态切换的用户 |
| **发生时间** | win98 主题功能引入 ~ 2026-07-28（持续影响直至本轮修复完成） |
| **持续时间** | 约数周（具体取决于 win98 支持上线时间） |
| **修复 Commits** | 5 个 |

## 事故描述

应用在 macOS 上支持 win98 复古主题时，为了呈现该主题标志性的直角矩形窗口，会通过 `roundedCorners: false` 将 BrowserWindow 设置为无边框样式。但初始实现中判断何时启用直角的逻辑存在缺陷，导致大量非 win98 主题场景也错误地应用了无边框窗口，进而引发一系列连锁问题：

1. **原生交通灯消失**：无边框窗口在 macOS 上会失去原生的红黄绿窗口控制按钮，设置窗口标题栏完全空白，用户无法正常关闭、最小化或缩放窗口。
2. **快捷键 `Cmd+M` 失效**：无边框窗口导致 AppKit 忽略 `performMiniaturize:` 调用，默认的最小化菜单项完全静默失效，用户习惯依赖的快捷键中断。
3. **主题切换时窗口形状无法实时更新**：`roundedCorners` 是 BrowserWindow 的创建时选项，没有运行时 setter。当用户在亮/暗模式或主题之间切换时，窗口形状停留在创建时的状态，必须重启应用才能看到变化，体验断裂。
4. **窗口重建带来的闪烁与闪烁**：最初的修复方案试图在主题切换时销毁并重建窗口来反映形状变化，这导致主窗口出现肉眼可见的关闭/重开过程，打破了原有的流畅切换体验，且设置窗口也被频繁重建。
5. **设置窗口 DOM 交通灯位置错位**：为了让设置窗口在无边框时仍能操作，采用了自定义 DOM 交通灯，但其绝对定位错误，将交通灯绘制在了内容标题上方。

这是一个涉及 macOS 窗口管理、主题系统与用户日常操作连贯性的复合问题，虽未造成数据丢失，但直接影响了所有使用 win98 主题（或曾尝试该主题）的用户的核心交互。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-28 21:49 | 修复方形窗口判断仅对活动模式生效，并修复 Cmd+M 失效 | `cc74c531` |
| 2026-07-28 21:55 | 引入主题切换时窗口重建机制，以匹配形状 | `ad51b1c5` |
| 2026-07-28 22:00 | 替代窗口重建方案，通过 CSS 实时切换主窗口形状，仅在全新增/移除 win98 时重建 | `a5212346` |
| 2026-07-28 22:11 | 设置窗口也采用与主窗口一致的机制，通过 CSS 实时切换形状 | `4d6aed65` |
| 2026-07-28 22:20 | 修复设置窗口 DOM 交通灯位置，使其吸附于窗口角 | `dc0d57e8` |

## 根因分析

### 核心问题：无边框窗口的判断逻辑过于宽松

`roundedCorners: false` 副作用极大——移除原生窗口装饰、禁用原生最小化行为。初始代码使用了一个松散的全局判断，只要亮色主题或暗色主题任意一方配置为 `win98`，就让所有窗口变为无边框。这导致用户在非 win98 的活动主题下（例如暗色现代主题 + 亮色 win98）也失去了窗口控制。

### 具体问题分解

#### 问题 1: 方形窗口判断覆盖了非活动模式

**文件**: `electron/main.ts`

**问题**：`shouldUseSquareWindowCorners()` 检查 `lightTheme === 'win98' || darkTheme === 'win98'`，未区分当前实际生效的是哪种模式。用户在 `dark` 模式下使用现代主题，却因为备选亮色主题是 win98 而得到无边框窗口，丢失原生交通灯和最小化能力。

```typescript
// 问题代码
function shouldUseSquareWindowCorners(): boolean {
    // ...
    const themeConfig = parsed?.themeConfig;
    return themeConfig?.lightTheme === 'win98' || themeConfig?.darkTheme === 'win98';
}
```

**修复**：引入 `isWin98ActiveMode()` 仅根据当前生效的模式（`dark`/`light`）判断是否应使用方形窗口。同时增加 `isWin98ConfiguredAnywhere()` 供后续主窗口机制使用。另外补充 `installApplicationMenu()` 为 macOS 手动构建含有自定义 Minimize 操作的菜单，绕过 AppKit 对无边框窗口的限制。

```typescript
// 修复代码
function isWin98ActiveMode(): boolean {
    const { themeConfig, mode } = readThemeConfig();
    if (!themeConfig) return false;
    const dark = mode === 'dark' || (mode !== 'light' && nativeTheme.shouldUseDarkColors);
    return (dark ? themeConfig.darkTheme : themeConfig.lightTheme) === 'win98';
}

// macOS 应用菜单，Window → Minimize 直接调用 minimize() 而非 performMiniaturize:
function installApplicationMenu() {
    // ...
    {
        label: 'Window',
        submenu: [
            {
                label: 'Minimize',
                accelerator: 'CmdOrCtrl+M',
                click: () => BrowserWindow.getFocusedWindow()?.minimize(),
            },
            // ...
        ],
    }
}
```

#### 问题 2: 主题切换时窗口形状无法实时更新

**文件**: `electron/main.ts`, `electron/preload.ts`, `src/contexts/ThemeContext.tsx`

**问题**：`roundedCorners` 是 BrowserWindow 构造选项，无法在运行时修改。当用户切换亮/暗模式或更换主题时，窗口形状保持创建时的状态，必须重启应用才能纠正，导致明显的视觉不一致。

初次修复方案（commit `ad51b1c5`）尝试在主题应用后触发 `window-sync-corner-style` IPC，主进程比较当前窗口创建时的形状与期望形状，若不一致则销毁并重建窗口。但该方法导致主窗口明显的关闭/重开闪烁，体验回退。

```typescript
// 问题代码 (尝试性修复，后放弃)
ipcMain.handle('window-sync-corner-style', async () => {
    if (win && !win.isDestroyed() && mainWinSquareCorners !== wantSquare && !win.isFullScreen()) {
        const url = old.webContents.getURL();
        saveWindowState(old);
        old.destroy();
        win = null;
        await createWindow();
        // restore hash route...
    }
});
```

**修复**：最终采用更精细的策略——主窗口本身是透明的且无需原生交通灯，因此可以**始终**以 `roundedCorners: false` 创建，但通过 CSS 实时绘制圆角或直角。只有 win98 从配置中完全加入或移除时才需重建窗口。`isWin98ConfiguredAnywhere()` 用于判断是否需要在创建时启用无边框；`sync-corner-style` 也只在这种全局状态变化时触发重建，日常主题切换零重建。

```typescript
// 修复代码
// 主窗口始终 borderless 当 win98 存在于任意槽位，CSS 控制视觉形状
mainWinSquareCorners = isWin98ConfiguredAnywhere();

// IPC 仅在 win98 在配置中新增或全部移除时重建
ipcMain.handle('window-sync-corner-style', async () => {
    if (win && !win.isDestroyed() && mainWinSquareCorners !== isWin98ConfiguredAnywhere() && !win.isFullScreen()) {
        // 重建逻辑
    }
});
```

#### 问题 3: 设置窗口也应支持无闪烁主题切换

**文件**: `electron/main.ts`, `src/pages/SettingsWindow.tsx`

**问题**：设置窗口最初遵循严格的活动模式判断（`isWin98ActiveMode`），切换主题会导致其被销毁重建（关闭再打开）。用户打开设置页面切换主题时，设置窗口消失并重新弹出，中断操作流。

**修复**：将设置窗口对齐主窗口的机制——也采用 `isWin98ConfiguredAnywhere()` 作为创建时无边框的依据，使日常主题切换完全通过 CSS 控制形状，不再重建窗口。同时，因为设置窗口在边框 less 模式下失去了原生交通灯，需在前端渲染自定义 DOM 交通灯，仅在非 win98 模式下显示，保持操作一致性。

```typescript
// 修复代码 - 设置窗口创建条件
settingsWinSquareCorners = isWin98ConfiguredAnywhere();

// 前端显现 DOM 交通灯
{isMac && win98ConfiguredAnywhere && !isWin98Theme && (
    <div className="fixed left-5 top-5 z-[70]" style={{ WebkitAppRegion: 'no-drag' }}>
        <WindowControls />
    </div>
)}
```

#### 问题 4: 设置窗口 DOM 交通灯位置错位

**文件**: `src/pages/SettingsWindow.tsx`

**问题**：自定义交通灯最初使用 `absolute` 定位在内容标题栏内部，视觉上压住了标题文字，与原生位置（窗口左上角）不符。

```tsx
// 问题代码
<div className="absolute left-5 top-5 z-50" ...>
    <WindowControls />
</div>
```

**修复**：改用 `fixed` 定位，`left-5 top-5`，z 值提高到 `z-[70]`，使其固定在窗口可视区域左上角，与原生交通灯位置一致，避免遮挡内容。

```tsx
// 修复代码
<div className="fixed left-5 top-5 z-[70]" style={{ WebkitAppRegion: 'no-drag' }}>
    <WindowControls />
</div>
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `cc74c531` | 修正方形窗口只对活动模式生效；新增自定义 macOS 菜单修复 Cmd+M |
| `ad51b1c5` | 引入 IPC `sync-corner-style`，主题切换时重建窗口以匹配形状（后弃用） |
| `a5212346` | 放弃重建方案，改为 CSS 实时切换形状；区分主/设置窗口策略 |
| `4d6aed65` | 设置窗口也采用 CSS 实时切换，无重建；添加 DOM 交通灯 |
| `dc0d57e8` | 修复设置窗口 DOM 交通灯定位，吸附于窗口左上角 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **窗口控制丢失** | 高 | 非 win98 主题下，设置窗口原生交通灯消失，无法关闭/最小化 |
| **快捷键失效** | 高 | Cmd+M 静默失效，打断用户习惯操作 |
| **主题切换断层** | 中 | 切换主题时窗口形状不更新，需重启应用，体验割裂 |
| **窗口闪烁** | 中 | 修复尝试阶段曾出现主窗口关闭/重开的闪烁 |
| **视觉错位** | 低 | 设置窗口自定义交通灯初期位于标题文字上方 |

## 经验教训

### 1. 面向副作用的平台 API 需要精确守卫

`roundedCorners: false` 在 macOS 上不仅改变窗口外观，还会系统性剥夺窗口管理能力。类似具有强副作用的 Electron 选项应通过严格的、与实际渲染模式对齐的条件来开关，而绝不能基于“是否有备选主题”这类松散判断。

**行动项**: 审查所有带有平台副作用的 BrowserWindow 选项（如 `titleBarStyle`, `frame`）的使用条件，确保它们与具体的 UI 状态严格绑定，并添加单元测试验证各种主题组合下的窗口创建参数。

### 2. 窗口形状应为渲染层职责，而非创建时的硬编码

窗口外观（圆角/直角）本质上是 UI 的一部分，应尽可能交给前端 CSS 处理，让创建时的平台参数成为一个宽泛的“容器模式”。本次事故证明，强行用创建时参数表达动态视觉属性必然导致重建或延迟。将视觉形状下沉到 CSS，仅在容器模式发生根本变化（如从有边框到完全无边框）时重建窗口。

**行动项**: 建立窗口管理规范：动态视觉属性应通过渲染层（CSS/主题变量）实现；底层窗口创建参数仅负责决定是否需要原生装饰、是否可透明等不变的基础模式。所有新视觉属性在引入前需评审是否符合此原则。

### 3. 修复快捷键问题不应局限于菜单，应理解平台机制

原始 Cmd+M 依赖 AppKit 默认行为，无边框窗口下直接瓦解。解决方案自己接管菜单动作比依赖平台行为更可控，尤其在多主题、多窗口模式下。未来类似的原生行为依赖应考虑降级或显式接管。

**行动项**: 梳理所有依赖原生行为的快捷键/菜单项，为可能在无边框或非标准窗口中出现的情况提供显式处理逻辑，并在主题或窗口样式变更的集成测试中覆盖。

### 4. 渐进式修复应避免引入更差的体验回退

第一次重建方案虽在逻辑上正确（形状最终匹配），但引入了窗口闪烁和状态恢复复杂性，用户体验反而下降。在选择技术方案时，应将“零刷新切换”作为硬性目标，迫使寻找 CSS 驱动的方案。

**行动项**: 在 Code Review 和设计阶段，为涉及用户可见窗口操作的更改设立明确的体验标准（如不得出现窗口关闭/重开闪烁），避免技术驱动的回归。

## 预防措施

### 短期
- [ ] 为 `isWin98ConfiguredAnywhere` 和 `isWin98ActiveMode` 添加单元测试，覆盖 `dark/light/system` 与各项主题组合。
- [ ] 增加 E2E 测试场景：在设置窗口中切换主题，验证窗口形状实时变化且无重建动画。
- [ ] 在 macOS 上对所有主题组合验证 Cmd+M、缩放、关闭等窗口操作均正常工作。
- [ ] 修复 DOM 交通灯在 win98 主题切换时的显示切换稳定性。

### 长期
- [ ] 将窗口形状（圆角/直角）完全迁移至一个 CSS 自定义属性，由主题系统统一控制，剥离 Electron 窗口级别的逻辑。
- [ ] 建立“主题影响分析检查清单”，覆盖窗口装饰、快捷键、系统菜单、拖拽区域等所有耦合点，新主题接入时逐项排查。
- [ ] 考虑将无边框模式下的菜单接管方案抽象为通用模块，供未来可能出现的其他无边框窗口复用。

## 架构建议

### 推荐的窗口形状控制模式

```
主题系统 (ThemeContext)
    │
    ├─ 写入 CSS 变量 (--window-corner-radius 等)
    │
    ▼
前端渲染层
    ├─ 主窗口透明背景 + CSS 圆角控制
    ├─ 设置窗口边框模式 + DOM 交通灯 + CSS 圆角
    │
    ▼
Electron 主进程
    ├─ 稳定的创建时参数：仅当 win98 存在/不存在于任何插槽时决定是否无边框
    └─ 快捷键与菜单：应用菜单显式处理 Minimize 等操作，不依赖原生行为
```

## 相关文档

- `electron/main.ts` - 窗口创建、形状判断逻辑、IPC 处理、应用菜单安装
- `electron/preload.ts` - 暴露 `syncSquareCorners` 接口给渲染进程
- `src/contexts/ThemeContext.tsx` - 主题切换后调用形状同步
- `src/pages/SettingsWindow.tsx` - 设置窗口 UI，DOM 交通灯渲染与定位