# Postmortem: 窗口关闭与托盘退出阻塞修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-289 |
| **严重级别** | P2 - 中等 (窗口关闭与退出行为缺陷) |
| **影响范围** | macOS 用户在退出应用/重启系统时受阻；Linux 平铺合成器用户关闭窗口后无法驻留托盘 |
| **发生时间** | 2026-10-10 ~ 2026-10-10 |
| **持续时间** | 约 0 小时（两修复提交于同日同时落地） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故涉及两个独立的窗口关闭与退出阻塞问题，均围绕 Electron 应用在退出或关闭窗口时的生命周期处理不当。

第一个问题发生在 macOS 上。当应用正在显示或排队通知时，用于展示通知的 fallback toast panel 是 `closable: false` 的 `BrowserWindow`。在 macOS 上，任何一个窗口拒绝关闭都会导致整个 `app.quit()` 被静默取消，进而阻止系统重启或关机。用户执行 Cmd+Q 或系统重启/关机时，Alma 仍然留在后台，必须手动强退后才能继续系统操作。

第二个问题发生在 Linux 平铺合成器（Hyprland、sway、i3、niri 等，包括 Omarchy 等发行版）上。此前有一个提交 `f283779d` 在这些环境中隐藏了窗口控制按钮，因此应用内用于“隐藏到托盘”的 × 按钮不再可用。用户只能通过合成器的原生关闭快捷键关闭窗口。这个原生关闭路径没有被当作“隐藏到托盘”处理，而是触发了 `window-all-closed`，导致应用直接退出，无法再驻留后台。

两个问题都是由窗口关闭事件与退出意图之间缺少正确映射引起，反映出应用在退出流程和平台窗口关闭语义上的防御性不足。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-10 03:46:33 | fix(main): don't let a leftover window cancel quit and block macOS restart (Discord: Alex) | `8c52adb4` |
| 2026-10-10 03:46:33 | fix(linux): closing the window on a tiling compositor hides to tray again (Discord: Kano) | `56aa8515` |

## 根因分析

### 问题 1: 不可关闭的通知面板阻塞 macOS 退出/重启

**文件**: `electron/notifications-manager.ts`

**问题**：fallback toast panel 通过 `BrowserWindow` 创建时设置了 `closable: false`。在 macOS 上，任何无法关闭的窗口都会取消 `app.quit()`。当通知面板正在显示或排队时，退出流程会因该窗口拒绝关闭而被取消。同时，`ensurePanel()` 没有退出状态保护，在退出过程中仍可能重新创建 panel，进一步加剧问题。

```typescript
// 问题代码 - 没有 before-quit 清理，且 ensurePanel 不感知退出状态
private themeSnapshot: NotificationThemeSnapshot | null = null;

constructor(opts: { rendererDist: string; viteDevServerUrl: string | undefined; preloadPath: string }) {
    this.rendererDist = opts.rendererDist;
    this.viteDevServerUrl = opts.viteDevServerUrl;
    this.preloadPath = opts.preloadPath;
    // ...
    this.registerIpc();
    this.registerDevShortcut();
}

private async ensurePanel(): Promise<BrowserWindow | null> {
    if (this.panel && !this.panel.isDestroyed()) {
        this.repositionPanelOnCursorDisplay(this.panel);
        return this.panel;
    }
    // 创建 panel 逻辑，无退出检查
    this.panel = panel;
    return panel;
}
```

**修复**：新增 `quitting` 标志，在 `before-quit` 时立即销毁 panel、取消空闲销毁计时器，并禁止后续创建或复用 panel。`ensurePanel()` 在退出时直接返回 `null`，创建完成后如果发现已进入退出状态则立即销毁。

```typescript
// 修复代码 - 退出时强制清理并阻止重建
private themeSnapshot: NotificationThemeSnapshot | null = null;

/** Set on before-quit; no panel may be (re)created while the app quits. */
private quitting = false;

constructor(opts: { rendererDist: string; viteDevServerUrl: string | undefined; preloadPath: string }) {
    this.rendererDist = opts.rendererDist;
    this.viteDevServerUrl = opts.viteDevServerUrl;
    this.preloadPath = opts.preloadPath;
    // ...
    this.registerIpc();
    this.registerDevShortcut();
    app.on('before-quit', () => {
        this.quitting = true;
        this.cancelIdleDestroy();
        if (this.panel && !this.panel.isDestroyed()) {
            this.panel.destroy();
        }
        this.panel = null;
        this.rendererReady = false;
    });
}

private async ensurePanel(): Promise<BrowserWindow | null> {
    if (this.quitting) return null;
    if (this.panel && !this.panel.isDestroyed()) {
        this.repositionPanelOnCursorDisplay(this.panel);
        return this.panel;
    }
    // 创建 panel 逻辑
    if (this.quitting) {
        panel.destroy();
        return null;
    }
    this.panel = panel;
    return panel;
}
```

### 问题 2: Agent browser 中页面的 `beforeunload` 处理器取消退出/重启

**文件**: `electron/main.ts`

**问题**：`web-contents-created` 事件处理器中只处理了 `will-attach-webview`，没有处理 `will-prevent-unload`。当隐藏的 agent-browser 窗口中的页面带有 `beforeunload` 处理器（例如 agent 交互过的表单、编辑器页面）时，该页面可以静默取消窗口关闭。在 macOS 上，这同样会导致整个 `app.quit()` 被取消，系统重启/关机被阻止。

```typescript
// 问题代码 - 没有覆盖 will-prevent-unload，页面 beforeunload 可取消关闭
app.on('web-contents-created', (_event, contents) => {
    contents.on('will-attach-webview', (_e, webPreferences) => {
        webPreferences.preload = WEBVIEW_GUEST_PRELOAD;
    });
    if (contents.getType() !== 'webview') return;
    onBrowserGuestCreated(contents);
});
```

**修复**：为 `web-contents-created` 增加 `will-prevent-unload` 监听器。当 `isIntentionalQuit` 为 `true`（即应用确实正在退出）时，调用 `event.preventDefault()` 以覆盖页面的阻挡行为，强制允许卸载。

```typescript
// 修复代码 - 退出进行时强制允许页面卸载
app.on('web-contents-created', (_event, contents) => {
    contents.on('will-attach-webview', (_e, webPreferences) => {
        webPreferences.preload = WEBVIEW_GUEST_PRELOAD;
    });
    // A page's beforeunload handler silently cancels closing its window, and
    // on macOS that cancels the whole app.quit() — so a site the agent browser
    // had interacted with (forms, editors) kept Alma alive at Cmd+Q and
    // blocked system restart/shutdown (Discord: Alex). Once a quit is
    // underway, always let pages unload.
    contents.on('will-prevent-unload', e => {
        if (isIntentionalQuit) e.preventDefault();
    });
    if (contents.getType() !== 'webview') return;
    onBrowserGuestCreated(contents);
});
```

### 问题 3: Linux 平铺合成器上原生关闭导致应用退出而非隐藏到托盘

**文件**: `electron/main.ts`

**问题**：在 Linux 平铺合成器环境中，由于窗口控制按钮被隐藏，用户只能使用合成器提供的原生关闭快捷键。该原生关闭路径不会触发应用内 × 按钮的隐藏到托盘逻辑，而是直接触发 `window-all-closed`，导致应用退出。此前 `win.on('close')` 只保存窗口状态，未在平铺合成器场景下拦截关闭并改为隐藏。

```typescript
// 问题代码 - close 事件只保存状态，平铺合成器原生关闭导致直接退出
win.on('close', () => {
    if (win && !win.isDestroyed()) {
        saveWindowState(win);
    }
});
```

**修复**：在 `close` 事件处理中增加平台/环境判断。当满足以下条件时，阻止默认关闭行为并改为 `win.hide()`：

- 不是主动退出（`!isIntentionalQuit`）
- 存在托盘图标（`tray` 存在）
- 当前平台是 Linux
- 当前环境隐藏窗口控制按钮（`shouldHideWindowControls()`）

这样，平铺合成器下的原生关闭行为与点击应用内 × 按钮的行为保持一致：隐藏到托盘，后台继续运行。

```typescript
// 修复代码 - 平铺合成器原生关闭时改为隐藏到托盘
win.on('close', event => {
    if (win && !win.isDestroyed()) {
        saveWindowState(win);
    }
    // On tiling compositors the in-app × (which hides to the tray) is not
    // rendered, so the compositor's close keybind is the only way to close
    // the window. Treat it like the × instead of letting window-all-closed
    // quit the app (Discord: Kano on Omarchy). Real quits set
    // isIntentionalQuit in before-quit first.
    if (!isIntentionalQuit && tray && process.platform === 'linux' && shouldHideWindowControls() && win && !win.isDestroyed()) {
        event.preventDefault();
        win.hide();
    }
});
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8c52adb4` | fix(main): don't let a leftover window cancel quit and block macOS restart (Discord: Alex) |
| `56aa8515` | fix(linux): closing the window on a tiling compositor hides to tray again (Discord: Kano) |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **退出/重启受阻** | 高 | macOS 用户在 Cmd+Q 或系统重启/关机时，如果通知面板正在显示/排队，或 agent-browser 页面存在 `beforeunload` 处理器，Alma 会静默取消退出，用户需先手动强制退出应用 |
| **无法驻留后台** | 中 | Linux 平铺合成器（Hyprland/sway/i3/niri 等）用户关闭主窗口时，应用直接退出而不是隐藏到托盘，无法继续后台运行 |
| **行为不一致** | 低 | 不同平台及窗口管理器下，窗口关闭行为不一致，影响用户对应用能否后台驻留的预期 |
| **通知面板残留/重建** | 低 | 退出过程中可能残留或重建不可关闭的 toast 窗口，进一步阻塞退出流程 |

## 经验教训

### 1. 退出流程必须集中、强制地覆盖所有可能阻止关闭的窗口和页面

macOS 的退出语义决定了任何窗口或页面拒绝关闭都可能取消整个 `app.quit()`。不能依赖默认的窗口关闭行为来满足退出意图，而必须在 `before-quit` 阶段主动标记退出状态，并强制清理所有可能阻塞的窗口、面板以及页面 `beforeunload` 处理器。

**行动项**: 审查所有 `BrowserWindow` 的 `closable` 选项和所有可能触发 `will-prevent-unload` 的页面路径，确保退出流程有统一的强制关闭机制。

### 2. 平台原生关闭语义与应用意图需要显式映射

Linux 平铺合成器的原生关闭快捷键与应用内 × 按钮触发的关闭事件路径不完全相同，但用户期望一致。将 UI 元素隐藏时，必须同步考虑该平台原生的替代关闭路径是否需要映射到相同的应用逻辑（如隐藏到托盘）。

**行动项**: 建立窗口关闭决策矩阵，覆盖 `intentional quit`、`close-to-tray`、`native close` 等场景，并为不同平台和窗口管理器编写测试用例。

### 3. 修改窗口控制可见性会影响用户关闭路径，需要做跨平台回归

提交 `f283779d` 隐藏了平铺合成器下的窗口控制按钮，但未同步修改关闭行为，导致 Linux 用户无法再隐藏到托盘。这说明改变窗口 UI 可见性时，必须评估其对用户关闭应用方式的影响，并在相关平台做回归测试。

**行动项**: 将窗口控制按钮可见性变更纳入跨平台回归测试清单，特别是 Linux 平铺合成器环境。

## 预防措施

### 短期

- [ ] 为 `notifications-manager` 添加退出时面板不阻塞 quit 的单元/集成测试
- [ ] 为 `web-contents-created` 添加带 `beforeunload` 页面的退出测试
- [ ] 在 Linux 平铺合成器环境手动验证关闭窗口后隐藏到托盘的行为
- [ ] 审查所有 `closable: false` 的 `BrowserWindow`，确认退出时是否有强制清理路径

### 长期

- [ ] 引入集中式 `QuitCoordinator`，统一管理退出流程，确保任何窗口/面板/页面都不能取消应用退出
- [ ] 建立跨平台窗口关闭 CI 矩阵，覆盖 macOS、Linux（Hyprland/sway/i3/niri 等）以及 Windows
- [ ] 文档化窗口关闭、托盘隐藏与退出的行为规范，明确不同平台下的用户预期

## 相关文档

- `electron/main.ts` - 主进程窗口生命周期、`close` 事件处理、`web-contents-created` 与 `will-prevent-unload` 覆盖
- `electron/notifications-manager.ts` - 通知面板生命周期、退出清理与 `ensurePanel` 退出状态保护