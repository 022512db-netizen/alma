# Postmortem: Electron "Object has been destroyed" 崩溃

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-005 |
| **严重级别** | P2 - 中 (应用崩溃但可恢复) |
| **影响范围** | 关闭窗口时的所有用户 |
| **发生时间** | 2026-01-08 ~ 2026-01-11 |
| **持续时间** | 约 72 小时 |
| **修复 Commits** | 3 个 |

## 事故描述

用户在关闭窗口时遇到 `TypeError: Object has been destroyed` 错误。这是 Electron 应用中的经典问题：当 `BrowserWindow` 对象被销毁后，仍有代码尝试访问它。

错误在三个不同的代码路径中发生：
1. 主题管理器广播主题变更
2. 主进程窗口控制 IPC 处理
3. Web 搜索窗口导航事件

## 时间线

| 时间 | 事件 | 位置 | Commit |
|------|------|------|--------|
| 01-08 | 主题广播崩溃 | themeManager.ts | `55d7069` |
| 01-10 | 窗口控制崩溃 | main.ts | `dc0d9c8` |
| 01-11 | 搜索窗口崩溃 | webSearch.ts | `13aeef8` |

## 根因分析

### 统一根因：异步操作完成时窗口已销毁

Electron 的事件驱动架构意味着处理器可能在窗口关闭后才执行。所有三个 bug 都源于同一模式：

```typescript
// 危险模式
someAsyncOperation().then(() => {
    window.webContents.send('message');  // 窗口可能已销毁！
});

// 或
window.webContents.on('event', () => {
    window.doSomething();  // 事件在窗口销毁后仍可能触发
});
```

### Bug 1: 主题管理器广播 (`55d7069`)

**文件**: `electron/plugins/themeManager.ts`

主题管理器遍历所有窗口发送 IPC 消息，但在迭代过程中某个窗口可能被关闭。

```typescript
// 问题代码
for (const win of BrowserWindow.getAllWindows()) {
    win.webContents.send('plugin-theme-apply', theme);  // 可能崩溃
}

// 修复代码
for (const win of BrowserWindow.getAllWindows()) {
    if (!win.isDestroyed()) {
        win.webContents.send('plugin-theme-apply', theme);
    }
}
```

### Bug 2: 窗口控制 IPC (`dc0d9c8`)

**文件**: `electron/main.ts`

IPC 处理器通过 `BrowserWindow.fromWebContents()` 获取窗口，但窗口可能在 IPC 发起和处理之间被销毁。

```typescript
// 问题代码
ipcMain.on('window-minimize', (event) => {
    const win = BrowserWindow.fromWebContents(event.sender);
    win.minimize();  // win 可能是 null 或已销毁
});

// 修复代码
ipcMain.on('window-minimize', (event) => {
    const win = BrowserWindow.fromWebContents(event.sender);
    if (win && !win.isDestroyed()) {
        win.minimize();
    }
});
```

还需要修复 `second-instance` 处理器：

```typescript
// 修复代码
app.on('second-instance', () => {
    if (win && !win.isDestroyed()) {
        if (win.isMinimized()) win.restore();
        win.focus();
    }
});
```

### Bug 3: Web 搜索导航事件 (`13aeef8`)

**文件**: `electron/tools/webSearch.ts`

Web 搜索功能创建窗口加载页面，在每次导航时注入反检测脚本。如果用户在页面加载时关闭窗口，事件处理器仍会触发。

```typescript
// 问题代码
searchWindow.webContents.on('did-start-navigation', () => {
    searchWindow.webContents.executeJavaScript(ANTI_DETECTION_SCRIPT);
});

// 修复代码
searchWindow.webContents.on('did-start-navigation', () => {
    if (searchWindow.isDestroyed()) return;
    searchWindow.webContents.executeJavaScript(ANTI_DETECTION_SCRIPT);
});
```

## 复现步骤

### 主题广播崩溃
1. 打开多个窗口
2. 触发主题变更（切换主题或通过插件）
3. 在主题应用过程中快速关闭其中一个窗口
4. 观察控制台错误

### 窗口控制崩溃
1. 打开应用
2. 快速连续点击最小化/最大化/关闭按钮
3. 或在关闭窗口的同时启动第二个应用实例

### 搜索窗口崩溃
1. 触发 Web 搜索功能
2. 在页面加载过程中关闭搜索窗口
3. 观察控制台错误

## 修复方案

### 防御性编程模式

所有访问 `BrowserWindow` 的代码都应该遵循这个模式：

```typescript
function safeWindowOperation(window: BrowserWindow | null, operation: () => void) {
    if (window && !window.isDestroyed()) {
        operation();
    }
}

// 使用
safeWindowOperation(win, () => {
    win.webContents.send('message');
});
```

### 窗口迭代安全模式

```typescript
function broadcastToAllWindows(channel: string, data: unknown) {
    for (const win of BrowserWindow.getAllWindows()) {
        if (!win.isDestroyed()) {
            win.webContents.send(channel, data);
        }
    }
}
```

### 事件处理器早期返回

```typescript
window.webContents.on('did-start-navigation', () => {
    if (window.isDestroyed()) return;
    // 安全操作
});
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始实现 | 未考虑窗口生命周期 |

## 修复事故的 Commits

| Commit | 位置 | 描述 |
|--------|------|------|
| `55d7069` | themeManager.ts | 广播前检查 isDestroyed |
| `dc0d9c8` | main.ts | IPC 处理器检查 isDestroyed |
| `13aeef8` | webSearch.ts | 导航事件检查 isDestroyed |

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **应用崩溃** | 控制台错误，可能导致功能异常 |
| **操作中断** | 快速操作可能被中断 |
| **用户困惑** | 无明确的用户反馈 |

## 经验教训

### 1. Electron 窗口生命周期管理

任何访问 `BrowserWindow` 或 `webContents` 的代码都必须：
- 检查窗口引用是否为 null
- 检查 `isDestroyed()` 状态
- 在事件处理器中早期返回

**行动项**: 创建 Electron 最佳实践文档，强调窗口生命周期。

### 2. 异步操作需要额外注意

在 Electron 中，以下情况特别危险：
- 遍历 `getAllWindows()` 并操作窗口
- 从 `fromWebContents()` 获取窗口
- 窗口事件处理器
- 延迟操作（setTimeout、Promise.then）

**行动项**: 添加 lint 规则检测未检查的窗口访问。

### 3. 建立窗口操作的包装函数

创建统一的窗口操作工具函数，内置安全检查：

```typescript
// electron/utils/windowUtils.ts
export function safeWebContentsSend(
    window: BrowserWindow | null,
    channel: string,
    ...args: unknown[]
) {
    if (window && !window.isDestroyed()) {
        window.webContents.send(channel, ...args);
    }
}

export function safeBroadcast(channel: string, ...args: unknown[]) {
    for (const win of BrowserWindow.getAllWindows()) {
        safeWebContentsSend(win, channel, ...args);
    }
}
```

**行动项**: 实现并推广使用这些工具函数。

## 预防措施

### 短期

- [ ] 审查所有 BrowserWindow 访问代码
- [ ] 添加 isDestroyed 检查到所有窗口操作
- [ ] 创建窗口操作的工具函数

### 长期

- [ ] 添加 ESLint 规则检测未保护的窗口访问
- [ ] 实现窗口管理器抽象层
- [ ] 添加窗口生命周期的单元测试

## 代码审查清单

审查 Electron 代码时，检查以下模式：

```
□ BrowserWindow.getAllWindows() 迭代中的操作是否安全
□ BrowserWindow.fromWebContents() 返回值是否检查 null
□ 窗口引用在异步操作后是否检查 isDestroyed
□ webContents 事件处理器是否检查窗口状态
□ IPC 处理器是否验证发送窗口仍然存在
```

## 相关文档

- `electron/main.ts` - 主进程窗口管理
- `electron/plugins/themeManager.ts` - 主题管理
- `electron/tools/webSearch.ts` - Web 搜索功能
- [Electron BrowserWindow 文档](https://www.electronjs.org/docs/latest/api/browser-window)
