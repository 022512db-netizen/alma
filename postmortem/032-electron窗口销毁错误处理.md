# Postmortem: Electron窗口销毁错误处理

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-027 |
| **严重级别** | P2 |
| **影响范围** | Electron 应用用户在窗口操作和 Web 搜索功能中遇到崩溃 |
| **发生时间** | 2026-01-10 至 2026-01-11 |
| **持续时间** | 约 1 天 |
| **修复 Commits** | 2 个 |

## 事故描述

Electron 应用中出现了多个"Object has been destroyed"错误，影响了用户的正常使用体验。这些错误主要发生在两个场景：

1. **窗口生命周期管理**：在窗口销毁过程中，主进程仍尝试访问已销毁的窗口对象，导致 TypeError
2. **Web 搜索功能**：搜索窗口在导航过程中被关闭时，did-start-navigation 事件处理器仍试图执行 JavaScript，触发销毁对象访问错误

这些错误导致应用在特定操作序列下出现不稳定行为，影响用户体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-01-10 01:37:59 | 修复主窗口生命周期管理中的销毁检查问题 | d82537d |
| 2026-01-11 01:31:03 | 修复 Web 搜索功能中的窗口销毁检查问题 | e730ce6 |

## 根因分析

### 问题 1: 主窗口生命周期管理缺失销毁检查

**问题**：在 `electron/main.ts` 中，多个 IPC 事件处理器和 second-instance 处理器没有在访问窗口对象前检查其是否已被销毁，导致在窗口关闭过程中出现 "Object has been destroyed" 错误。

**修复**：
```typescript
// 修复前的代码可能直接访问窗口方法
mainWindow.show()
mainWindow.minimize()

// 修复后添加 isDestroyed() 检查
if (!mainWindow.isDestroyed()) {
    mainWindow.show()
}
if (!mainWindow.isDestroyed()) {
    mainWindow.minimize()
}
```

### 问题 2: Web 搜索窗口导航事件处理缺失销毁检查

**问题**：在 `electron/tools/webSearch.ts` 中，`did-start-navigation` 事件处理器没有检查窗口是否已被销毁，当用户在页面导航过程中关闭搜索窗口时，会触发访问已销毁对象的错误。

**修复**：
```typescript
// 修复后在 did-start-navigation 处理器中添加检查
webContents.on('did-start-navigation', () => {
    if (searchWindow.isDestroyed()) return;
    // 执行其他逻辑
});
```

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **应用稳定性** | 用户在执行窗口最小化、最大化、关闭等操作时可能遇到应用异常 |
| **搜索功能** | Web 搜索功能在特定时序下可能导致错误，影响搜索体验 |
| **用户体验** | TypeError 错误可能导致功能失效，降低应用可靠性 |

## 经验教训

### 1. Electron 窗口生命周期管理的重要性
在 Electron 应用中，窗口对象的生命周期管理至关重要。必须在每次访问窗口对象前检查其状态，特别是在异步操作和事件处理器中。

### 2. 竞态条件的防护
窗口销毁和事件处理之间存在竞态条件，需要通过适当的检查机制来避免访问已销毁的对象。

### 3. 统一的错误处理模式
应该建立统一的窗口访问模式，确保所有窗口操作都遵循相同的安全检查流程。

## 预防措施

### 短期
- [x] 在所有窗口 IPC 处理器中添加 `isDestroyed()` 检查
- [x] 在 Web 搜索功能的事件处理器中添加销毁状态检查
- [ ] 对现有代码进行全面审查，确保没有遗漏的窗口访问点

### 长期
- [ ] 建立 Electron 窗口管理的最佳实践指南
- [ ] 实现窗口包装器类，自动处理销毁检查
- [ ] 添加 ESLint 规则，强制要求窗口访问前进行销毁检查
- [ ] 建立自动化测试，覆盖窗口生命周期的边界情况

## 相关文档

- `electron/main.ts` - 主进程窗口管理
- `electron/tools/webSearch.ts` - Web 搜索功能实现
- Electron 官方文档：BrowserWindow 生命周期管理

---