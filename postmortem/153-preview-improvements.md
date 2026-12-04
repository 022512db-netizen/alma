# Postmortem: 预览功能改进

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-153 |
| **严重级别** | P2 - 中等 (用户体验缺陷) |
| **影响范围** | 所有使用“预览”画中画（PIP）和内置预览浏览器的用户 |
| **发生时间** | 2026-07-14 17:13 ~ 2026-07-14 19:56 |
| **持续时间** | 约 2 小时 43 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

预览功能存在两个严重影响用户体验的缺陷：

1. **画中画（PIP）窗口定位错误**：在多显示器环境下，PIP 窗口始终被固定在主显示器的右上角，无视 Alma 主窗口所在的显示器。用户拖动或调整 PIP 窗口后的位置不会被保存，每次重新打开预览都需要重新调整位置。这导致在非主显示器上使用应用时，预览窗口与应用脱节，操作流被频繁打断。

2. **预览浏览器无法复用登录状态**：内嵌的预览 `<webview>` 是一个独立的会话，没有任何机制利用用户已安装在系统中的 Chrome/Edge/Brave 等浏览器的登录态。用户每次在预览中打开需要登录的网站（如 GitHub、Gmail）都必须手动输入凭据，严重降低了工具调用和结果预览的效率。

两者共同导致预览功能在实际使用中显得割裂且低效，用户不得不反复调整窗口位置和重复登录，背离了“就地预览”的设计初衷。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-14 17:13 | 实现浏览器 Cookie 导入功能，预览可复用浏览器登录态 | `6e213a27` |
| 2026-07-14 19:56 | 修复 PIP 窗口定位逻辑，使其跟随应用所在显示器并保存位置 | `a027bd4f` |

## 根因分析

### 问题 1: PIP 窗口硬编码主显示器定位

**文件**: `electron/preview-pip.ts`

**问题**：创建 PIP 窗口时直接调用 `screen.getPrimaryDisplay()` 并固定计算右上角坐标，未考虑多显示器场景。同时缺乏位置持久化，用户手动拖拽的布局在关闭后丢失。

```typescript
// 问题代码
const display = screen.getPrimaryDisplay();
const w = 380;
const h = 250;
const margin = 16;
win = new BrowserWindow({
    width: w,
    height: h,
    minWidth: 220,
    minHeight: 150,
    x: display.workArea.x + display.workArea.width - w - margin,
    y: display.workArea.y + margin,
    // ...
});
```

**修复**：引入辅助函数 `findMainWindow()` 定位 Alma 主窗口所在的显示器，使用 `screen.getDisplayMatching(bounds)` 取代 `getPrimaryDisplay()`；默认位置改为主窗口右下角（附着感）；增加 `loadSavedBounds()` / `saveBounds()` 将用户拖拽/调整后的尺寸与位置持久化到 `userData/preview-pip-state.json`，并在窗口 `moved` 和 `resized` 事件中自动保存。

```typescript
// 修复代码 — 基于主窗口所在显示器的默认位置
function defaultBounds(): PipBounds {
    const main = findMainWindow();
    if (main && !main.isDestroyed()) {
        const b = main.getBounds();
        const wa = screen.getDisplayMatching(b).workArea;
        let x = b.x + b.width - DEFAULT_W - MARGIN;
        let y = b.y + b.height - DEFAULT_H - MARGIN;
        x = Math.max(wa.x + MARGIN, Math.min(x, wa.x + wa.width - DEFAULT_W - MARGIN));
        y = Math.max(wa.y + MARGIN, Math.min(y, wa.y + wa.height - DEFAULT_H - MARGIN));
        return { x, y, width: DEFAULT_W, height: DEFAULT_H };
    }
    // 后备：光标所在显示器
    const wa = screen.getDisplayNearestPoint(screen.getCursorScreenPoint()).workArea;
    return { x: wa.x + wa.width - DEFAULT_W - MARGIN, y: wa.y + wa.height - DEFAULT_H - MARGIN, width: DEFAULT_W, height: DEFAULT_H };
}

// 窗口创建时恢复持久化位置
const bounds = loadSavedBounds() ?? defaultBounds();
win = new BrowserWindow({
    width: bounds.width,
    height: bounds.height,
    x: bounds.x,
    y: bounds.y,
    // ...
});
// 监听拖拽/缩放，自动保存
win.on('moved', saveBounds);
win.on('resized', saveBounds);
```

### 问题 2: 预览浏览器缺少登录态复用机制

**文件**: `electron/main.ts`, `electron/preload.ts`, `electron/tools/chromeProfileImporter.ts`, `src/components/artifacts/preview/PreviewContainer.tsx`

**问题**：预览使用的 `<webview>` 运行在独立会话中（之前是非持久化分区），没有任何导入用户已有浏览器登录状态的途径。用户在外部浏览器（Chrome/Edge/Brave 等）中已登录的网站，在预览中打开时都会变成登出状态，形成极大的操作摩擦。

**修复**：新增完整的浏览器 Cookie 导入链路：

1. **`chromeProfileImporter.ts`**：发现本地所有 Chromium 系浏览器的配置文件，读取 “Safe Storage” 密码并解密 Cookie 数据库，将 Cookie 注入目标 Electron 会话分区 `persist:alma-browser`。
2. **`main.ts`**：注册 `browser-profile:list`（列出可导入配置文件）和 `browser-profile:import`（执行导入）两个 IPC 处理器。
3. **`preload.ts`**：通过 `contextBridge` 暴露 `window.almaBrowserProfile` API 给渲染进程。
4. **`PreviewContainer.tsx`**：在预览工具栏增加“导入登录态”按钮，弹出配置文件选择器，选择后导入对应浏览器的 Cookie 并重载预览。

关键代码示例 —— macOS 下从 Keychain 读取密码并派生出 AES 密钥：

```typescript
export async function importProfile(opts: ImportProfileOptions): Promise<ImportResult> {
    // ...
    const key = await deriveMacKey(catalogFor(opts.source)!);
    // 从 Cookies 数据库读取并解密 cookie，使用 session.cookies.set 写入目标分区
    // ...
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `6e213a27` | 实现从 Chrome/Edge/Brave 等浏览器导入 Cookie 的功能，预览可复用浏览器登录态 |
| `a027bd4f` | 修复 PIP 窗口定位逻辑，使其跟随应用所在屏幕并保存用户调整后的位置 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **多显示器支持缺失** | 中 | PIP 窗口始终出现在主显示器，与应用窗口分离，打断工作流 |
| **状态丢失** | 中 | 用户手动拖拽的位置在 PIP 关闭后丢失，每次需要重新调整 |
| **重复登录** | 中 | 预览内置浏览器无法复用已有登录态，用户频繁手动输入凭据，降低效率 |
| **工具调用体验差** | 低 | 权限请求或需要登录的网页在预览中失败，引发困惑 |

## 经验教训

### 1. 多显示器场景必须从设计之初考虑

PIP 窗口的定位逻辑直接调用了 `getPrimaryDisplay()`，说明早期实现默认用户仅在一个屏幕上工作。在实际使用中，多显示器已是常态，任何全局 UI 组件都应基于上下文（如主窗口位置、光标位置）确定屏幕。

**行动项**: 对所有使用 `screen.getPrimaryDisplay()` 的窗口或 UI 组件进行全面审查，替换为上下文感知的 `getDisplayMatching()` 或 `getDisplayNearestPoint()`。

### 2. 嵌入式浏览器应优先复用好用户现有登录态

内置 webview 的独立会话虽然保证了隔离，但完全牺牲了用户的已有登录状态。Codex 等竞品已证明，通过安全地导入浏览器 Cookie 可以大幅提升内嵌浏览体验。当前实现仅支持 macOS，未来需覆盖 Windows/Linux，并考虑安全边界（如 Cookie 域过滤）。

**行动项**: 为 Chrome Profile Importer 编写 macOS 外的平台密钥提供者，并增加单元测试验证解密与注入逻辑的正确性；在 UI 中增加隐私说明，让用户了解导入操作的范围。

### 3. 用户界面状态应持久化以保持上下文连续性

PIP 窗口的位置、尺寸是用户主动调整的工作布局，关闭窗口后丢失相当于每次强制用户重新构图。对于用户可调整的浮动面板，应默认保存状态，除非用户显式重置。

**行动项**: 制定 UI 组件状态持久化规范：所有用户可拖拽/缩放的悬浮窗口保存位置到 `userData`，下次打开时恢复；同时提供恢复默认位置的快捷操作。

## 预防措施

### 短期
- [ ] 增加跨显示器场景的自动化测试（PIP 窗口创建、移动后重新打开）
- [ ] 验证 `preview-pip-state.json` 持久化在关闭/重启应用后的正确性
- [ ] 补充浏览器 Cookie 导入操作的日志，方便排查解密失败或 Keychain 权限问题

### 长期
- [ ] 将 PIP 窗口定位逻辑抽取为独立模块，供未来其他悬浮窗复用
- [ ] 实现 Windows/Linux 下的 Cookie 密钥提供者，使导入功能全平台可用
- [ ] 设计预览会话的混合模式：默认隔离，但允许用户一键导入指定域名的 Cookie 而非全部，平衡安全与便利

## 相关文档

- `electron/preview-pip.ts` — PIP 窗口创建、定位与持久化逻辑
- `electron/main.ts` — 新增 `browser-profile:list/import` IPC 处理器
- `electron/preload.ts` — 暴露 `almaBrowserProfile` API 到渲染进程
- `electron/tools/chromeProfileImporter.ts` — Chromium 浏览器配置文件发现、Keychain 解密、Cookie 导入核心实现
- `src/components/artifacts/preview/PreviewContainer.tsx` — 预览工具栏增加导入登录态按钮及配置文件选择器交互