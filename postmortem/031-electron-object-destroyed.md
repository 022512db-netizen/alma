# Postmortem: Electron对象销毁错误

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-031 |
| **严重级别** | P1 - 高 (应用崩溃) |
| **影响范围** | 所有使用网页搜索功能和窗口控制操作的用户 |
| **发生时间** | 2026-01-10 ~ 2026-01-11 |
| **持续时间** | 约 24 小时 |
| **修复 Commits** | 2 个 |

## 事故描述

当用户在使用网页搜索功能时关闭搜索窗口，或在主窗口销毁过程中进行窗口控制操作（最小化、最大化、关闭、隐藏）时，应用会抛出 "Object has been destroyed" 错误。这个错误是由于在 Electron 窗口对象已经被销毁后，代码仍然尝试访问窗口的方法和属性导致的。该问题会导致应用崩溃，严重影响用户体验，特别是在用户快速操作窗口或在网页搜索过程中意外关闭窗口时。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-10 01:37 | 修复主窗口和 IPC 处理器中的对象销毁错误 | `74bce7c` |
| 01-11 01:31 | 修复网页搜索窗口导航处理中的对象销毁错误 | `fc59085` |

## 根因分析

### 核心问题：缺少对象生命周期检查

Electron 应用中的 BrowserWindow 对象在销毁后变成无效引用，但代码在访问这些对象的方法前没有进行有效性检查，导致运行时错误。

### 问题 1: 主窗口的 second-instance 处理器缺少销毁检查

**文件**: `electron/main.ts`

**问题**：在处理第二个实例启动时，代码直接访问主窗口对象的方法，没有检查窗口是否已被销毁。

```typescript
// 问题代码
app.on('second-instance', () => {
    // When a second instance is launched, focus the existing window
    if (win) {
        if (win.isMinimized()) {
            win.restore();
        }
    }
});
```

**修复**：在访问窗口方法前添加 `isDestroyed()` 检查。

```typescript
// 修复代码
app.on('second-instance', () => {
    // When a second instance is launched, focus the existing window
    if (win && !win.isDestroyed()) {
        if (win.isMinimized()) {
            win.restore();
        }
    }
});
```

### 问题 2: IPC 窗口控制处理器缺少销毁检查

**文件**: `electron/main.ts`

**问题**：四个 IPC 处理器（window-minimize、window-maximize、window-close、window-hide）都存在相同问题，获取发送方窗口后直接调用窗口方法，没有检查对象有效性。

```typescript
// 问题代码
ipcMain.handle('window-minimize', event => {
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    if (senderWindow) {
        senderWindow.minimize();
    }
});

ipcMain.handle('window-maximize', event => {
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    if (senderWindow) {
        if (senderWindow.isMaximized()) {
            senderWindow.unmaximize();
            return false;
        } else {
            senderWindow.maximize();
            return true;
        }
    }
});
```

**修复**：在所有 IPC 处理器中添加 `isDestroyed()` 检查。

```typescript
// 修复代码
ipcMain.handle('window-minimize', event => {
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    if (senderWindow && !senderWindow.isDestroyed()) {
        senderWindow.minimize();
    }
});

ipcMain.handle('window-maximize', event => {
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    if (senderWindow && !senderWindow.isDestroyed()) {
        if (senderWindow.isMaximized()) {
            senderWindow.unmaximize();
            return false;
        } else {
            senderWindow.maximize();
            return true;
        }
    }
});
```

### 问题 3: 网页搜索窗口导航事件处理器缺少销毁检查

**文件**: `electron/tools/webSearch.ts`

**问题**：在搜索窗口的 `did-start-navigation` 事件处理器中，直接执行 JavaScript 代码注入，没有检查窗口是否已被销毁。

```typescript
// 问题代码
// Inject anti-detection script before page loads
searchWindow.webContents.on('did-start-navigation', () => {
    searchWindow.webContents.executeJavaScript(ANTI_DETECTION_SCRIPT).catch(() => {
        // Ignore errors - script might fail on some pages
    });
});
```

**修复**：在执行 JavaScript 前检查搜索窗口是否已被销毁。

```typescript
// 修复代码
// Inject anti-detection script before page loads
searchWindow.webContents.on('did-start-navigation', () => {
    if (searchWindow.isDestroyed()) return;
    searchWindow.webContents.executeJavaScript(ANTI_DETECTION_SCRIPT).catch(() => {
        // Ignore errors - script might fail on some pages
    });
});
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `74bce7c` | 在主窗口和所有 IPC 窗口控制处理器中添加 isDestroyed() 检查 |
| `fc59085` | 在网页搜索窗口的导航事件处理器中添加 isDestroyed() 检查 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **应用崩溃** | 严重 | 用户操作窗口控制时应用异常终止 |
| **搜索功能异常** | 高 | 网页搜索过程中关闭窗口导致错误 |
| **用户体验下降** | 高 | 频繁的对象销毁错误影响正常使用 |
| **数据丢失风险** | 中 | 应用崩溃可能导致未保存的工作丢失 |

## 经验教训

### 1. Electron 对象生命周期管理的重要性

在 Electron 应用中，BrowserWindow 和 WebContents 对象有明确的生命周期，一旦销毁就不能再访问。**必须在每次访问前检查对象状态**。

**行动项**: 建立 Electron 对象访问的标准模式，要求所有窗口操作前检查 `isDestroyed()` 状态。

### 2. 事件处理器中的防御性编程

异步事件处理器（如 `did-start-navigation`、`second-instance`）在执行时，触发事件的对象可能已经被销毁。必须采用防御性编程策略。

**行动项**: 审查所有 Electron 事件处理器，确保都有适当的对象有效性检查。

### 3. IPC 通信的安全性

IPC 处理器在处理来自渲染进程的请求时，发送方窗口可能在处理过程中被销毁，需要在操作前验证对象状态。

**行动项**: 为所有 IPC 处理器添加统一的窗口有效性检查中间件。

## 预防措施

### 短期

- [ ] 审查所有 BrowserWindow 和 WebContents 的使用位置，添加缺失的 isDestroyed() 检查
- [ ] 为 Electron 对象操作创建安全包装函数
- [ ] 添加窗口生命周期相关的单元测试

### 长期

- [ ] 实现统一的 Electron 对象管理器，自动处理生命周期检查
- [ ] 建立 ESLint 规则检测直接访问可能被销毁对象的代码模式
- [ ] 为所有 IPC 处理器实现统一的错误处理和对象验证中间件
- [ ] 添加 E2E 测试覆盖窗口快速创建和销毁的场景

## 架构建议

### 推荐的 Electron 对象访问模式

```typescript
// 安全的窗口操作包装函数
function safeWindowOperation<T>(
    window: BrowserWindow | null, 
    operation: (win: BrowserWindow) => T
): T | null {
    if (window && !window.isDestroyed()) {
        try {
            return operation(window);
        } catch (error) {
            console.error('Window operation failed:', error);
            return null;
        }
    }
    return null;
}

// 使用示例
safeWindowOperation(win, (window) => {
    if (window.isMinimized()) {
        window.restore();
    }
    window.focus();
});
```

### IPC 处理器标准模式

```typescript
ipcMain.handle('window-operation', (event, ...args) => {
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    return safeWindowOperation(senderWindow, (window) => {
        // 执行具体的窗口操作
        return window.someMethod(...args);
    });
});
```

## 相关文档

- `electron/main.ts` - 主进程窗口控制和 IPC 处理器
- `electron/tools/webSearch.ts` - 网页搜索功能窗口管理