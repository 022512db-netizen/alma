# Postmortem: Cannot create BrowserWindow before app is ready

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-046 |
| **严重级别** | P1 - 高 (应用启动失败) |
| **影响范围** | 应用启动时所有用户 |
| **发生时间** | 2026-01-24 |
| **修复 Commits** | 1 个 |

## 事故描述

应用在启动时崩溃，错误信息为：`Cannot create BrowserWindow before app is ready`。这是 Electron 应用中的经典时序问题：IPC 处理器在模块加载时注册，但其中包含的 `new BrowserWindow()` 调用只能在 `app.whenReady()` 完成后执行。

错误堆栈：
```
Error: Cannot create BrowserWindow before app is ready
    at _d (app:///out/main/index.js:1:752728)
    at App.? (app:///out/main/index.js:1:755504)
    at App.emit (node:events:519:28)
    at emitter.emit (app:///node_modules/@sentry/electron/esm/main/integrations/electron-breadcrumbs.js:92:28)
```

## 根因分析

### 统一根因：IPC 处理器注册时机早于 app.whenReady()

在 `electron/main.ts` 中，所有 `ipcMain.handle()` 调用都在模块加载时同步执行（约第 700-2360 行），而 `app.whenReady()` 直到第 2363 行才被调用。这意味着如果渲染进程在应用完全就绪前发送 IPC 请求，处理器可能尝试创建 BrowserWindow 而导致崩溃。

### 受影响的代码路径

以下函数/处理器在 `app.whenReady()` 之前注册，且会创建 BrowserWindow：

1. **openSettingsWindow()** - 第 281 行
2. **openShareWindow()** - 第 364 行
3. **createWindow()** - 第 588 行
4. **createQuickChatWindow()** - 第 949 行
5. **openPromptAppRunnerFromShortcut()** - 第 1546 行
6. **prompt-app-runner-open** IPC 处理器 - 第 851 行
7. **gallery-window-open** IPC 处理器 - 第 1124 行
8. **lightbox-window-open** IPC 处理器 - 第 1247 行
9. **livecoding-window-open** IPC 处理器 - 第 1348 行
10. **webfetch-open-debug-window** IPC 处理器 - 第 2058 行
11. **websearch-open-debug-window** IPC 处理器 - 第 2092 行
12. **websearch-open-xiaohongshu-debug-window** IPC 处理器 - 第 2122 行
13. **plugin-show-input-box** IPC 处理器 - 第 2209 行

### 时序问题示意

```
模块加载（同步）
├── 第 63 行: app.requestSingleInstanceLock()
├── 第 69-78 行: app.on('second-instance') 注册
├── 第 700-2360 行: 所有 IPC 处理器注册 ← 问题：窗口创建代码在此
└── 第 2363 行: app.whenReady().then() ← 此时应用才准备就绪

问题场景:
1. 渲染进程快速初始化
2. 在 app.whenReady() 完成前发送 IPC 请求
3. 处理器尝试调用 new BrowserWindow()
4. 错误："Cannot create BrowserWindow before app is ready"
```

## 复现步骤

1. 启动应用
2. 在某些时序条件下（如 Sentry 集成触发事件），IPC 处理器可能在应用完全就绪前被调用
3. 观察控制台错误

## 修复方案

### 核心修复：在窗口创建前确保 app.whenReady()

为所有创建 BrowserWindow 的函数和 IPC 处理器添加 `await app.whenReady()` 调用。由于 `app.whenReady()` 在应用已就绪时会立即返回，这不会影响正常操作的性能。

```typescript
// 修复前
function openSettingsWindow(initialTab?: string): string {
    // ... 可能在 app 未就绪时执行
    settingsWin = new BrowserWindow({ ... });
}

// 修复后
async function openSettingsWindow(initialTab?: string): Promise<string> {
    // 确保 app 已就绪
    await app.whenReady();

    // ... 安全地创建窗口
    settingsWin = new BrowserWindow({ ... });
}
```

### 修复的函数/处理器列表

1. `openSettingsWindow()` - 改为 async，添加 `await app.whenReady()`
2. `openShareWindow()` - 改为 async，添加 `await app.whenReady()`
3. `createWindow()` - 改为 async，添加 `await app.whenReady()`
4. `createQuickChatWindow()` - 改为 async，添加 `await app.whenReady()`
5. `openPromptAppRunnerFromShortcut()` - 改为 async，添加 `await app.whenReady()`
6. `prompt-app-runner-open` 处理器 - 添加 `await app.whenReady()`
7. `gallery-window-open` 处理器 - 添加 `await app.whenReady()`
8. `lightbox-window-open` 处理器 - 添加 `await app.whenReady()`
9. `livecoding-window-open` 处理器 - 添加 `await app.whenReady()`
10. `webfetch-open-debug-window` 处理器 - 添加 `await app.whenReady()`
11. `websearch-open-debug-window` 处理器 - 添加 `await app.whenReady()`
12. `websearch-open-xiaohongshu-debug-window` 处理器 - 添加 `await app.whenReady()`
13. `plugin-show-input-box` 处理器 - 添加 `await app.whenReady()`

## 经验教训

### 1. Electron 应用启动时序

任何创建 `BrowserWindow` 的代码都必须确保在 `app.whenReady()` 之后执行。最安全的做法是在每个窗口创建函数开头添加 `await app.whenReady()` 防护。

**行动项**: 为所有窗口创建代码添加 `app.whenReady()` 防护

### 2. 防御性编程模式

```typescript
// 推荐的窗口创建模式
async function createSomeWindow() {
    // 1. 确保 app 已就绪
    await app.whenReady();

    // 2. 检查是否已存在
    if (existingWindow && !existingWindow.isDestroyed()) {
        existingWindow.focus();
        return;
    }

    // 3. 安全地创建窗口
    existingWindow = new BrowserWindow({ ... });
}
```

### 3. 与 PM-005 的关系

本次事故与 PM-005（Object has been destroyed）相关但不同：
- PM-005：窗口销毁后仍访问窗口对象
- PM-046：应用未就绪时尝试创建窗口

两者都涉及 BrowserWindow 生命周期管理，建议一起审查。

## 预防措施

### 短期

- [x] 为所有窗口创建函数添加 `await app.whenReady()` 防护
- [ ] 审查其他可能在 app ready 前调用的代码

### 长期

- [ ] 考虑将所有 IPC 处理器注册移到 `app.whenReady().then()` 内部
- [ ] 添加 ESLint 规则检测未保护的 `new BrowserWindow()` 调用
- [ ] 创建窗口创建的工具函数，内置所有必要检查

## 代码审查清单

审查 Electron 主进程代码时，检查以下模式：

```
□ 所有 new BrowserWindow() 调用前是否确保 app.whenReady()
□ IPC 处理器中的窗口创建是否有时序保护
□ 全局快捷键处理器中的窗口创建是否安全
□ 应用激活事件处理器中的窗口创建是否安全
```

## 相关文档

- `electron/main.ts` - 主进程窗口管理
- `postmortem/005-electron-object-destroyed.md` - 相关的窗口生命周期问题
- [Electron app.whenReady() 文档](https://www.electronjs.org/docs/latest/api/app#appwhenready)
