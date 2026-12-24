# Postmortem: QuickChat Hummingbird 捕获信息未正确注入

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-112 |
| **严重级别** | P2 - 中等（核心体验受损，功能可用但结果错误） |
| **影响范围** | 所有在 macOS 上使用 QuickChat，并依赖 Hummingbird“当前屏幕上下文 / front app”注入能力的用户；尤其是首次打开 QuickChat、通过快捷键呼出 QuickChat、以及期望看到 Hummingbird 上下文 chip 的场景 |
| **发生时间** | 2026-04-19 ~ 2026-04-20 |
| **持续时间** | 约 29 分钟 43 秒 |
| **修复 Commits** | 2 个 |

## 事故描述

在 QuickChat 引入完整的 Hummingbird 风格上下文捕获管线后，系统设计目标是：在 QuickChat 窗口展示前，先捕获用户当前前台应用及其可遍历内容，并将结果缓存到 renderer，在用户发送消息时作为 `hummingbirdContext` 注入模型请求。然而首版实现存在多个时序与缓存读取问题，导致该上下文在实际使用中**经常为空、被错误清空，或未能在 UI chip 中展示**。

用户侧表现为：

1. QuickChat 打开后，Hummingbird 上下文 chip 经常为空；
2. 实际发送消息时，原本应该注入的“当前应用 / 选中文本 / 上下文内容”未被带入模型；
3. 首次打开窗口时尤其容易复现，因为 `ready-to-show` 路径没有与后续 show 路径保持一致的预热捕获逻辑；
4. 某些前台应用本身是 Electron 应用时，会被错误识别为“本应用”，从而被保护逻辑直接丢弃；
5. renderer 在挂载时错误地重新触发捕获，而此时前台应用已变成 Alma 自身，导致刚刚捕获到的有效结果被 `null` 覆盖。

该问题不属于数据安全或数据泄漏事故，但直接影响 QuickChat 的核心卖点之一：**“打开即理解你当前正在看的内容”**。从功能上看，QuickChat 仍可正常对话，但上下文增强能力大面积失效，因此定级为 **P2**。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-19 23:41:30 +0800 | 引入完整 QuickChat Hummingbird 捕获链路：预热捕获、IPC 推送、renderer 缓存、server 透传与 fallback | `b43201be` |
| 2026-04-20 00:11:13 +0800 | 修复 chip 实际未被填充的问题：修正 show() 焦点竞争、首次 ready-to-show 未预热、renderer 挂载时误重捕获、过度宽泛的 own-app 过滤 | `fc7818e4` |

## 根因分析

### 核心问题：捕获时机与窗口抢焦点存在竞争，导致“预热捕获”在逻辑上成立、在时序上失效

QuickChat 的设计假设是“在窗口展示之前，前台应用仍然是用户原本正在使用的应用”。但首版实现中，`showQuickChatWindow()` 里只是**异步 fire-and-forget** 地启动 `kickoffQuickChatCapture()`，紧接着就在同一轮事件循环中执行 `quickChatWin.show()` 与 `focus()`。  
由于底层 Swift probe 依赖 `NSWorkspace.frontmostApplication`，窗口一旦抢到焦点，探测到的前台应用就会变成 Alma 自己，导致：

- `isOwnApp()` 返回 true；
- 预热缓存被清空；
- renderer 收到的上下文为空；
- 发送路径带不出应有的 `hummingbirdContext`。

这不是单一代码 bug，而是一个**典型的跨进程 UI 焦点时序问题**：功能意图正确，但“启动捕获”与“真正拿到结果”之间存在时间差，而 UI 展示提前破坏了采样前提。

---

### 问题 1：`show()` 与前台应用捕获存在焦点竞争

**文件**: `electron/main.ts`

**问题**：首版代码在展示 QuickChat 前只是“启动”捕获，但并未等待前台应用元数据采集完成。`show()` 抢焦点后，Swift probe 实际读取到的是 Alma 自身，导致结果被 own-app guard 丢弃，Hummingbird chip 为空。

```typescript
// 问题代码
export async function showQuickChatWindow(opts?: { focus?: boolean }): Promise<void> {
    // Kick off capture BEFORE showing — otherwise the window steals focus
    // and the frontmost becomes our own app. Don't await here; we want the
    // window to appear immediately. The capture runs in parallel and pushes
    // to the renderer when ready.
    void kickoffQuickChatCapture();

    if (!quickChatWin || quickChatWin.isDestroyed()) {
        createQuickChatWindow();
        return;
    }
    quickChatWin.show();
    if (opts?.focus !== false) {
        quickChatWin.focus();
        quickChatWin.webContents.send('quick-chat-focus-input');
    }
}
```

**修复**：将“前台应用元数据采集”变为显式等待，仅保留较慢的 `traverseApp()` 异步执行。这样窗口显示前就已锁定正确 frontmost app，避免被自身窗口抢焦点污染。

```typescript
// 修复代码
export async function showQuickChatWindow(opts?: { focus?: boolean }): Promise<void> {
    await kickoffQuickChatCapture();

    if (!quickChatWin || quickChatWin.isDestroyed()) {
        createQuickChatWindow();
        return;
    }
    quickChatWin.show();
    if (opts?.focus !== false) {
        quickChatWin.focus();
        quickChatWin.webContents.send('quick-chat-focus-input');
    }
}
```

---

### 问题 2：首次打开窗口的 `ready-to-show` 路径没有执行正确的预热捕获

**文件**: `electron/main.ts`

**问题**：对于“窗口尚未存在”的首次打开场景，代码走的是 `createQuickChatWindow()` -> `ready-to-show` -> `show()` 路径。首版 `ready-to-show` 处理器只负责展示窗口和聚焦输入框，没有在 `show()` 前做捕获，因此第一次打开 QuickChat 时几乎必然失去正确 front app。

```typescript
// 问题代码
// Show window after load to prevent flashing
quickChatWin.once('ready-to-show', () => {
    if (quickChatWin && !quickChatWin.isDestroyed()) {
        quickChatWin.show();
        // Auto-focus the input field
        quickChatWin.webContents.send('quick-chat-focus-input');
    }
});
```

**修复**：把预热捕获逻辑移动到 `ready-to-show` 的 `show()` 之前，确保首次创建窗口与后续重复打开窗口的行为一致。

```typescript
// 修复代码
// Show window after load to prevent flashing. Capture the frontmost
// app FIRST (while it's still the user's app) before show() steals
// focus — otherwise the chip stays empty on first-open.
quickChatWin.once('ready-to-show', async () => {
    if (!quickChatWin || quickChatWin.isDestroyed()) return;
    try {
        await kickoffQuickChatCapture();
    } catch {
        /* non-fatal */
    }
    if (!quickChatWin || quickChatWin.isDestroyed()) return;
    quickChatWin.show();
    quickChatWin.webContents.send('quick-chat-focus-input');
});
```

同时，窗口切换和快捷键路径中对“首次创建”的处理也去掉了额外的异步补救式 capture，明确交由 `ready-to-show` 统一管理：

```typescript
// 问题代码
ipcMain.handle('quick-chat-window-toggle', async () => {
    if (quickChatWin && !quickChatWin.isDestroyed()) {
        if (quickChatWin.isVisible()) {
            quickChatWin.hide();
            return 'hidden';
        } else {
            await showQuickChatWindow();
            return 'shown';
        }
    } else {
        createQuickChatWindow();
        // Kick off capture alongside the creation; the renderer will pick
        // it up once the preload script has wired the IPC listener.
        void kickoffQuickChatCapture();
        return 'created';
    }
});
```

```typescript
// 修复代码
ipcMain.handle('quick-chat-window-toggle', async () => {
    if (quickChatWin && !quickChatWin.isDestroyed()) {
        if (quickChatWin.isVisible()) {
            quickChatWin.hide();
            return 'hidden';
        } else {
            await showQuickChatWindow();
            return 'shown';
        }
    } else {
        // First-time creation — ready-to-show in createQuickChatWindow
        // handles the pre-warm capture (synchronously, before show()).
        createQuickChatWindow();
        return 'created';
    }
});
```

---

### 问题 3：renderer 挂载时错误地“重捕获”，把有效缓存覆盖成空值

**文件**: `src/pages/QuickChat.tsx`, `electron/main.ts`, `electron/preload.ts`

**问题**：renderer 设计上需要在挂载时“追赶” main 进程中已经预热完成但尚未订阅到的捕获结果。首版实现错误地调用了 `recaptureContext()`，这会重新触发一次新的 `kickoffQuickChatCapture()`。  
但此时 QuickChat 窗口通常已经成为前台应用，因此重新探测只会得到 Alma 本身，接着被 `isOwnApp()` 过滤为 `null`，进而把前面真实捕获到的有效结果抹掉。

```typescript
// 问题代码 - renderer
api.recaptureContext?.()
    .then(snapshot => {
        if (snapshot?.front) setFrontAppContext(snapshot.front);
        if (snapshot?.traversal) setTraversalResult(snapshot.traversal);
```

```typescript
// 问题代码 - main
ipcMain.handle('quick-chat:recapture-context', async () => {
    await kickoffQuickChatCapture();
    return { front: lastQuickChatFront, traversal: lastQuickChatTraversal };
});
```

**修复**：将“只读获取缓存”和“显式重新采集”拆成两个 IPC：

1. `quick-chat:get-cached-context`：只读，不触发重采集，供 renderer 挂载时追赶缓存；
2. `quick-chat:recapture-context`：保留给未来“刷新上下文”按钮等显式操作。

```typescript
// 修复代码 - preload
getCachedContext: () => ipcRenderer.invoke('quick-chat:get-cached-context'),
recaptureContext: () => ipcRenderer.invoke('quick-chat:recapture-context'),
getFrontAppContext: () => ipcRenderer.invoke('quick-chat:get-front-app-context'),
traverseApp: (pid: number) => ipcRenderer.invoke('quick-chat:traverse-app', pid),
```

```typescript
// 修复代码 - main
ipcMain.handle('quick-chat:get-cached-context', async () => {
    return {
        front: lastQuickChatFront,
        traversal: lastQuickChatTraversal,
        appIconDataUrl: lastQuickChatAppIconDataUrl,
    };
});
```

```typescript
// 修复代码 - renderer
api.getCachedContext?.()
    .then(snapshot => {
        if (snapshot?.front) setFrontAppContext(snapshot.front);
        if (snapshot?.traversal) setTraversalResult(snapshot.traversal);
```

这次修复的关键不只是“换了一个接口”，而是明确区分了两类语义：

- **挂载补读缓存**：只读、无副作用；
- **用户主动刷新**：允许重新采样，接受上下文变化。

---

### 问题 4：own-app 保护规则过宽，误伤合法前台应用

**文件**: `electron/main.ts`

**问题**：首版 own-app 过滤规则使用了宽泛的正则：

```typescript
// 问题代码
const OWN_APP_BUNDLE_PATTERNS = [/com\.alma/i, /\.alma$/i, /electron/i];

function isOwnApp(ctx: FrontAppContext | null): boolean {
    if (!ctx) return false;
    if (ctx.bundleId) {
        for (const p of OWN_APP_BUNDLE_PATTERNS) if (p.test(ctx.bundleId)) return true;
    }
    if (ctx.appName && /alma/i.test(ctx.appName)) return true;
    return false;
}
```

其中 `/electron/i` 会把任何 Electron 应用都判定为“本应用”。这意味着如果用户前台使用的是 Slack、Discord、Claude Desktop、ChatGPT Desktop 或其他 Electron 系应用，捕获结果也可能被错误丢弃。

**修复**：改为仅匹配明确已知的 Alma bundle ID，并增加 `pid === process.pid` 的精确判定，同时将 appName 判断缩小到完全匹配 Alma。

```typescript
// 修复代码
const OWN_APP_BUNDLE_IDS = new Set([
    'com.yetone.alma', // packaged
    'com.github.Electron', // dev mode (electron-prebuilt default)
    'com.electron.electron', // dev mode alt
]);

function isOwnApp(ctx: FrontAppContext | null): boolean {
    if (!ctx) return false;
    if (ctx.bundleId && OWN_APP_BUNDLE_IDS.has(ctx.bundleId)) return true;
    if (ctx.pid != null && ctx.pid === process.pid) return true;
    if (ctx.appName && /^alma$/i.test(ctx.appName)) return true;
    return false;
}
```

这是一个典型的“安全/保护逻辑过度泛化”问题：  
保护逻辑本意正确——避免应用捕获自身；但规则过宽导致对外部应用的误杀，直接降低了功能可用性。

---

### 问题 5：首次缓存追赶能力不完整，probe 返回结构缺少字段支持

**文件**: `electron/services/focusedWindowProbe.ts`

**问题**：在第二次修复中，主进程开始将缓存中的 `appIconDataUrl` 一并返回给 renderer，用于完整恢复 Hummingbird chip 展示。但 probe 的默认空结果结构中此前未显式包含 `appPath` 字段，导致围绕应用图标获取的后续链路不够完整，影响 UI 对首次捕获结果的恢复能力。

```typescript
// 问题代码
return {
    pid: null,
    appName: null,
    bundleId: null,
    windowTitle: null,
    url: null,
    focusedElement: null,
```

**修复**：为空结果补齐 `appPath` 字段，保持结构一致性，为主进程后续读取应用图标提供统一输入。

```typescript
// 修复代码
return {
    pid: null,
    appName: null,
    bundleId: null,
    appPath: null,
    windowTitle: null,
    url: null,
    focusedElement: null,
```

这一问题本身不是主因，但它暴露出一个更深层问题：**当 UI 展示依赖跨进程缓存回放时，数据结构必须在“成功结果”和“空结果”之间保持完全一致**，否则 renderer 的恢复逻辑会变得脆弱。

---

### 问题 6：首次版本虽然建立了完整链路，但“架构正确 ≠ 交互正确”

**文件**: `electron/main.ts`, `electron/preload.ts`, `src/pages/QuickChat.tsx`, `electron/server.ts`

**问题**：首个功能 commit 已经完成了从主进程预热、IPC 推送、renderer 缓存、发送时透传、server 端 fallback 的完整链路：

- `kickoffQuickChatCapture()` 在 main 中采集并推送；
- preload 暴露 `onFrontAppContext` / `onTraversedContent`；
- renderer 缓存并通过 `generateResponse({ hummingbirdContext })` 发送；
- server 接收 `hummingbirdContext` 并在 fallback 路径中使用 XML 格式。

从系统设计角度看，这一版“管线是闭环的”；但由于**关键的 show/focus 时序、首次 ready-to-show 路径以及 mount catch-up 语义**没有被正确处理，导致闭环实际运行失败。  
这说明根因不在于“缺少能力”，而在于**对 UI 生命周期与采样窗口之间关系的建模不完整**。

## 修复方案

### 1. 将“前台应用采样”从异步触发改为显示前同步等待

只等待快速的 front-app 元数据读取，不等待较慢的 AX 树遍历，从而在用户几乎无感知的前提下，保证采样对象正确。

### 2. 统一首次创建与后续显示路径

将首次打开场景中的预热采集放入 `ready-to-show`，确保“第一次打开”和“第 N 次打开”具有一致行为，不再依赖分散在 toggle / shortcut 里的补丁式调用。

### 3. 区分“读取缓存”和“重新采集”两种语义

renderer 在挂载时只能读取已有缓存，不应重触发采样；显式刷新才允许重新采样。通过新增 `quick-chat:get-cached-context` 消除了 mount-time 的副作用。

### 4. 缩小 own-app guard 的匹配范围

将宽泛的正则判断替换为明确的 bundle ID 集合 + 当前进程 PID 检查，避免误伤普通 Electron 应用。

### 5. 补齐缓存结构，保证首次 UI 恢复完整

为 `FrontAppContext` 空值结构补齐 `appPath`，使 app icon 获取和 chip 回放具有一致数据契约。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b43201be` | feat(quickchat): full LittleBird Hummingbird-style capture pipeline |
| `fc7818e4` | fix(quickchat): actually populate the Hummingbird chip |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **上下文注入缺失** | 高 | QuickChat 发送时未能带入预期的前台应用、选中文本或遍历上下文 |
| **Hummingbird chip 为空** | 高 | UI 上无法展示“当前应用上下文”，削弱用户对功能是否生效的信心 |
| **首次打开体验异常** | 高 | 第一次呼出 QuickChat 时最容易复现，用户会误以为功能完全不可用 |
| **Electron 应用误判** | 中 | 当前台应用是其他 Electron 程序时，捕获可能被错误丢弃 |
| **体验不一致** | 中 | 同样的 QuickChat 操作在首次打开、再次打开、renderer 刚挂载时表现不一致 |
| **功能可信度下降** | 中 | 用户无法确定模型是否真正理解了“我当前正在看的内容” |

## 经验教训

### 1. “在 show() 前启动”不等于“在 show() 前完成”

在 UI/系统探测类功能中，尤其是依赖 OS frontmost window / accessibility 状态的场景，**启动时机**和**结果生效时机**是两个不同概念。  
如果结果需要依赖“当前仍然是用户原应用”这个前提，那么就必须等待关键采样完成，而不是仅仅 fire-and-forget。

**行动项**: 为所有依赖 frontmost app、active element、selection 的链路建立“必须在焦点切换前完成”的设计约束文档，并在代码审查中强制检查。

### 2. 首次路径必须被视为一等路径，而不是特殊分支

很多 UI 问题只出现在“首次创建窗口”场景，因为它走的是 `ready-to-show`、preload 订阅尚未稳定、renderer 尚未挂载的组合路径。  
这次事故表明：**首次打开不是边界情况，而是主路径之一**。

**行动项**: 为所有弹窗/面板类功能补充“首次创建”与“后续显示”两套集成测试，确保行为一致。

### 3. 缓存读取 API 与主动刷新 API 必须严格分离

renderer 挂载时需要的是“把已经发生过的事情同步回来”，而不是“重新做一遍”。  
如果将二者混在同一个 IPC 中，就会在挂载、恢复、刷新等场景产生隐性副作用。

**行动项**: 建立 IPC 设计规范，要求接口在命名和语义上明确区分：
- `get*` / `read*`：只读、无副作用
- `refresh*` / `recapture*`：有副作用、允许重算

### 4. 保护逻辑应尽量使用精确标识，而不是宽泛模式匹配

`/electron/i` 这样的规则看似方便，实际上会把一个技术栈类别错误地当成一个产品身份。  
在本事故中，这直接造成合法前台应用被误判为“本应用”。

**行动项**: 审查所有“防自捕获 / 防自引用 / 防循环”逻辑，优先使用 bundle ID、PID、实例 ID 等精确标识。

## 预防措施

### 短期
- [ ] 增加 QuickChat Hummingbird 捕获的集成测试，覆盖“首次打开 / 再次打开 / 快捷键打开 / renderer 挂载追赶缓存”场景
- [ ] 为 `showQuickChatWindow()` 和 `ready-to-show` 路径增加时序日志，记录 capture 开始、front-app 返回、show()、focus() 的时间点
- [ ] 增加 own-app guard 命中日志，记录 bundleId、pid、appName，便于定位误判
- [ ] 在 renderer 侧增加调试态显示，明确区分“缓存命中”“实时推送”“主动刷新”三种上下文来源

### 长期
- [ ] 将 QuickChat 上下文捕获抽象为统一的状态机：`idle -> prewarming -> front-ready -> traversal-ready -> consumed`
- [ ] 为前台应用捕获链路建立端到端自动化测试，模拟焦点切换与首次窗口创建时序
- [ ] 为 IPC 接口建立契约测试，校验只读接口不会触发副作用
- [ ] 将 UI chip 展示与发送 payload 使用同一份缓存快照，避免“看见的”和“实际发出的”不一致

## 相关文档

- `electron/main.ts` - QuickChat 窗口展示、预热捕获、IPC 入口与 own-app 过滤逻辑
- `electron/preload.ts` - 向 renderer 暴露 Hummingbird 上下文相关 IPC API
- `electron/server.ts` - 接收 `hummingbirdContext` 并用于请求注入与 fallback 渲染
- `electron/services/focusedWindowDaemon.ts` - 长驻 focused-window Swift daemon 生命周期管理
- `electron/services/focusedWindowParsers.ts` - 按应用类型解析 AX 遍历结果
- `electron/services/focusedWindowProbe.ts` - front app 采集、遍历、Hummingbird 上下文渲染
- `src/pages/QuickChat.tsx` - QuickChat 页面缓存前台应用/遍历结果并展示 chip
- `src/lib/newChatThreads.ts` - QuickChat/新线程相关上下文接入点
- `src/services/chatApiClient.ts` - 发送 `generateResponse({ hummingbirdContext })` 到服务端
- `electron/main.ts` / `electron/preload.ts` / `src/pages/QuickChat.tsx` - 本次事故主要修复文件
- `electron/services/focusedWindowProbe.ts` - 本次事故中补齐字段结构的探测文件