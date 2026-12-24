# Postmortem: Appshots 快捷键守护进程与路由触发故障

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-133 |
| **严重级别** | P1 - 高严重（核心功能不可用/明显影响用户主流程） |
| **影响范围** | 所有在 macOS 上使用 Appshots 的用户，尤其是首次配置快捷键、未授予辅助功能权限、或通过快捷键触发截图并依赖自动路由到聊天线程的用户 |
| **发生时间** | 2026-05-23 ~ 2026-05-24 |
| **持续时间** | 约 5 小时 07 分钟 |
| **修复 Commits** | 4 个 |

## 事故描述

本次事故集中暴露在 Appshots 功能的三个关键路径上：**快捷键守护进程启动**、**设置页热键配置反馈**、以及**快捷键触发后的页面路由**。用户在 Settings 中配置 Appshots 热键时，首次操作会触发 Swift 守护进程冷启动，导致 1~3 秒甚至更长的明显卡顿；在某些情况下，`CGEvent.tapCreate` 被错误地放在没有 `CFRunLoop` 的线程中执行，进而造成 `appshot_monitor_start` 最长 20 秒超时，守护进程读循环阻塞，表现为“设置热键特别卡”“最终失败”或根本无法生效。与此同时，当守护进程拒绝启动监控（最常见是未授予 Accessibility 权限）时，前端/服务层仍错误地把热键状态当作成功保存，造成 UI 显示已开启但实际不会触发。另一个独立但同样严重的问题出现在前端路由层：`useAppshotShortcut` 在 `<HashRouter>` 之外调用 `useNavigate` / `useLocation`，引发 React Router 运行时错误并导致白屏。最后，即便功能恢复，默认将 Appshot 投递到“新线程”的产品行为也与大多数用户使用路径不符，造成截图落点与预期不一致，进一步放大了故障感知。整体上，这是一次由**线程模型设计错误、异步启动流程缺乏状态反馈、UI 状态与真实系统状态不一致、以及 Router 上下文边界误用**共同导致的多点故障。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-23 | fix(appshots): unstall daemon — run CGEventTap on dedicated monitor thread | `465d6e36` |
| 2026-05-23 | fix(appshots): surface setHotkey errors + prewarm daemon | `f80c7f4b` |
| 2026-05-24 | fix(appshots): drop useNavigate — AppContent renders the Router | `42415977` |
| 2026-05-24 | fix(appshots): default target is now 'current' thread | `6156bb4f` |

## 根因分析

### 问题 1: 在无 CFRunLoop 的线程中创建 CGEventTap，导致守护进程阻塞与超时

**文件**: `computer-use/src/BareModifierMonitor.swift`

**问题**：  
`CGEvent.tapCreate` 以及相关的 `tapEnable`、`CFRunLoopAddSource` 操作对线程上下文有严格要求，需要在具备有效 `CFRunLoop` 的线程上运行。原实现将这些逻辑混合在普通线程/队列模型中处理，并且 `start()` 会同步等待监控启动完成。当 `CGEvent.tapCreate` 在无 `CFRunLoop` 的上下文中被调用时，会出现间歇性阻塞，直接卡住 daemon 的 socket read pump，造成设置页调用 `appshot_monitor_start` 卡顿、超时，后续所有热键配置请求都显著变慢。

```swift
// 问题代码
private var thread: Thread?
private let lock = NSLock()

@discardableResult
func start(hotkey: Hotkey?) -> (started: Bool, error: String?) {
    lock.lock()
    let prev = currentHotkey
    lock.unlock()

    if prev == hotkey, eventTap != nil { return (true, nil) }

    stop()

    guard let hk = hotkey else { return (true, nil) }
    guard isSupported() else { return (false, "Accessibility permission not granted") }

    let mask: CGEventMask = (1 << CGEventType.flagsChanged.rawValue)
    let selfPtr = Unmanaged.passUnretained(self).toOpaque()

    guard let tap = CGEvent.tapCreate(
        tap: .cgSessionEventTap,
        place: .headInsertEventTap,
        options: .defaultTap,
        eventsOfInterest: mask,
        callback: { _, type, event, userInfo in
            guard let userInfo else { return Unmanaged.passUnretained(event) }
            let monitor = Unmanaged<BareModifierMonitor>.fromOpaque(userInfo).takeUnretainedValue()
            monitor.handle(type: type, flags: event.flags)
            return Unmanaged.passUnretained(event)
        },
        userInfo: selfPtr
    ) else {
        return (false, "CGEvent.tapCreate returned nil — Accessibility not granted, or a higher-priority tap claimed the slot")
    }

    let source = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, tap, 0)

    lock.lock()
    currentHotkey = hk
    eventTap = tap
    runLoopSource = source
    leftDown = false; rightDown = false
    firstTapAt = nil; lastFireAt = nil
    lock.unlock()

    let t = Thread {
        CFRunLoopAddSource(CFRunLoopGetCurrent(), source, .commonModes)
        CGEvent.tapEnable(tap: tap, enable: true)
        CFRunLoopRun()
    }
    t.name = "alma-appshot-monitor"
    thread = t
    t.start()

    AppshotEvents.shared.broadcast(topic: "appshot.monitor", payload: [
        "type": "ready",
        "hotkey": hk.rawValue,
    ])
    return (true, nil)
}

func stop() {
    lock.lock()
    let tap = eventTap
    let source = runLoopSource
    eventTap = nil
    runLoopSource = nil
    currentHotkey = nil
    leftDown = false; rightDown = false
    firstTapAt = nil; lastFireAt = nil
    lock.unlock()

    if let tap = tap {
        CGEvent.tapEnable(tap: tap, enable: false)
        if let source = source {
            CFRunLoopSourceInvalidate(source)
        }
    }
    thread = nil
}
```

**修复**：  
重构为**专用监控线程**模型：首次使用时懒启动一个持久化 `MonitorThread`，在线程内部初始化并保持 `CFRunLoopRun()` 常驻；所有 CG 相关操作统一通过 `CFRunLoopPerformBlock + CFRunLoopWakeUp` 投递到该线程执行。这样 `tapCreate` / `tapEnable` / `invalidate` 永远运行在有 runloop 的线程上。同时，`start()` 改为**异步提交后立即返回**，避免 socket 读循环被同步卡死；启动结果通过 `appshot.monitor` 事件通道异步发回 `ready` / `error`。

```swift
// 修复代码
private let stateLock = NSLock()
private var monitorRunLoop: CFRunLoop?
private var monitorRunLoopSourceKeepalive: CFRunLoopSource?
private var monitorThread: Thread?
private let monitorReadyGate = DispatchSemaphore(value: 0)

@discardableResult
func start(hotkey: Hotkey?) -> (started: Bool, error: String?) {
    guard isSupported() else { return (false, "Accessibility permission not granted") }

    ensureMonitorThread()
    guard let rl = monitorRunLoop else {
        return (false, "Failed to start Appshots monitor thread")
    }

    let target = hotkey
    CFRunLoopPerformBlock(rl, CFRunLoopMode.commonModes.rawValue) { [weak self] in
        self?.applyHotkeyOnMonitorThread(target)
    }
    CFRunLoopWakeUp(rl)
    return (true, nil)
}

func stop() {
    guard let rl = monitorRunLoop else { return }
    CFRunLoopPerformBlock(rl, CFRunLoopMode.commonModes.rawValue) { [weak self] in
        self?.teardownTapOnMonitorThread()
    }
    CFRunLoopWakeUp(rl)
}

private func ensureMonitorThread() {
    stateLock.lock()
    let alreadyUp = monitorThread != nil
    stateLock.unlock()
    if alreadyUp { return }

    let t = Thread { [weak self] in
        self?.monitorThreadMain()
    }
    t.name = "alma-appshot-monitor"
    stateLock.lock()
    monitorThread = t
    stateLock.unlock()
    t.start()
    _ = monitorReadyGate.wait(timeout: .now() + 1.0)
}

private func monitorThreadMain() {
    let rl = CFRunLoopGetCurrent()!
    var ctx = CFRunLoopSourceContext()
    ctx.version = 0
    let keepalive = CFRunLoopSourceCreate(kCFAllocatorDefault, 0, &ctx)
    if let keepalive = keepalive {
        CFRunLoopAddSource(rl, keepalive, CFRunLoopMode.commonModes)
    }

    stateLock.lock()
    monitorRunLoop = rl
    monitorRunLoopSourceKeepalive = keepalive
    stateLock.unlock()
    monitorReadyGate.signal()

    CFRunLoopRun()
}

private func applyHotkeyOnMonitorThread(_ hotkey: Hotkey?) {
    teardownTapOnMonitorThread()

    guard let hk = hotkey else {
        stateLock.lock()
        currentHotkey = nil
        stateLock.unlock()
        return
    }

    let mask: CGEventMask = (1 << CGEventType.flagsChanged.rawValue)
    let selfPtr = Unmanaged.passUnretained(self).toOpaque()

    guard let tap = CGEvent.tapCreate(
        tap: .cgSessionEventTap,
        place: .headInsertEventTap,
        options: .defaultTap,
        eventsOfInterest: mask,
        callback: { _, type, event, userInfo in
            guard let userInfo else { return Unmanaged.passUnretained(event) }
            let monitor = Unmanaged<BareModifierMonitor>.fromOpaque(userInfo).takeUnretainedValue()
            monitor.handle(type: type, flags: event.flags)
            return Unmanaged.passUnretained(event)
        },
        userInfo: selfPtr
    ) else {
        emitError("CGEvent.tapCreate returned nil — Accessibility not granted to Alma Computer Use, or a higher-priority tap claimed the slot")
        return
    }

    let source = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, tap, 0)
    let rl = CFRunLoopGetCurrent()!
    CFRunLoopAddSource(rl, source, .commonModes)
    CGEvent.tapEnable(tap: tap, enable: true)

    stateLock.lock()
    currentHotkey = hk
    eventTap = tap
    runLoopSource = source
    leftDown = false; rightDown = false
    firstTapAt = nil; lastFireAt = nil
    stateLock.unlock()

    emitReady(hk)
}
```

---

### 问题 2: 冷启动成本直接暴露给用户，首次设置热键明显卡顿

**文件**: `electron/main.ts`, `electron/services/appshotService.ts`, `src/components/settings/AppshotsSettings.tsx`, `electron/preload.ts`, `electron/electron-env.d.ts`

**问题**：  
原实现中，用户第一次在设置页选择 Appshots 热键时，前端会直接发起真实 daemon RPC。这一步需要启动 Swift helper（`NSApplication + CGEventTap + Unix socket accept`），在冷盘或首次加载场景下可能需要 1~3 秒。由于没有预热，且 UI 使用阻塞式 busy 状态，用户会明显感觉“选择器卡住”“设置特别慢”。

```typescript
// 问题代码
// electron/preload.ts
captureNow: () => ipcRenderer.invoke('appshot:capture-now') as Promise<boolean>,

// electron/services/appshotService.ts
getState(): AppshotState {
    return {
        supported: this.isSupported(),
        platform: process.platform,
        configuredHotkey: this.currentHotkey,
        isActive: this.unsubscribe != null && this.currentHotkey != null,
    };
}

// src/components/settings/AppshotsSettings.tsx
const [busy, setBusy] = useState(false);

useEffect(() => {
    void refresh();
}, [refresh]);

const setHotkey = useCallback(
    async (hk: Hotkey | null) => {
        if (!window.appshots) return;
        setBusy(true);
        setError(null);
        try {
            const next = await window.appshots.setHotkey(hk);
            setState(next);
            onUpdate({ appshots: { hotkey: hk } });
        } catch (e) {
            setError(e instanceof Error ? e.message : String(e));
        } finally {
            setBusy(false);
        }
    },
    [onUpdate]
);
```

**修复**：  
增加 `prewarm()` 接口，在应用启动后约 1.5 秒后台预热 daemon；设置页挂载时也会主动预热并显示“Warming up Computer Use helper…”提示。同时，选择器 UI 改为**乐观更新**：用户选中值后标签立即变化，等待中的 spinner 仅作为装饰，不再阻塞整个交互链路。

```typescript
// 修复代码
// electron/electron-env.d.ts
prewarm: () => Promise<{ ok: boolean; error?: string }>;

// electron/preload.ts
prewarm: () => ipcRenderer.invoke('appshot:prewarm') as Promise<{ ok: boolean; error?: string }>,

// electron/main.ts
setTimeout(() => {
    void appshotService.prewarm().then(r => {
        if (!r.ok) console.warn('[Appshots] prewarm failed:', r.error);
    });
}, 1500);

// electron/services/appshotService.ts
async prewarm(): Promise<{ ok: boolean; error?: string }> {
    if (!this.isSupported()) return { ok: false, error: 'unsupported_platform' };
    try {
        await computerUseManager.ping();
        return { ok: true };
    } catch (err) {
        const msg = err instanceof Error ? err.message : String(err);
        return { ok: false, error: msg };
    }
}

// src/components/settings/AppshotsSettings.tsx
const [pending, setPending] = useState<Hotkey | null | undefined>(undefined);
const [warmingDaemon, setWarmingDaemon] = useState(true);
const prewarmedRef = useRef(false);

useEffect(() => {
    void refresh();
    if (prewarmedRef.current || !window.appshots?.prewarm) {
        setWarmingDaemon(false);
        return;
    }
    prewarmedRef.current = true;
    let cancelled = false;
    void window.appshots
        .prewarm()
        .then(r => {
            if (cancelled) return;
            if (!r.ok && r.error) {
                setError(`Computer Use helper unreachable: ${r.error}`);
            }
        })
        .finally(() => {
            if (!cancelled) setWarmingDaemon(false);
        });
    return () => {
        cancelled = true;
    };
}, [refresh]);

const setHotkey = useCallback(
    async (hk: Hotkey | null) => {
        if (!window.appshots) return;
        setPending(hk);
        setError(null);
        onUpdate({ appshots: { hotkey: hk } });
        try {
            const next = (await window.appshots.setHotkey(hk)) as AppshotState;
            setState(next);
            if (next.error?.message) {
                setError(next.error.message);
            }
        } catch (e) {
            setError(e instanceof Error ? e.message : String(e));
        } finally {
            setPending(undefined);
        }
    },
    [onUpdate]
);
```

---

### 问题 3: 热键配置失败未向上层暴露，UI 与真实状态不一致

**文件**: `electron/services/appshotService.ts`, `src/components/settings/AppshotsSettings.tsx`, `electron/electron-env.d.ts`

**问题**：  
原服务层在 `setHotkey()` 中即使监控启动失败，也仍会更新 `currentHotkey`，造成设置页显示“已配置成功”，但实际上 daemon 没有 arm 成功，快捷键永远不会触发。最常见场景是未授予辅助功能权限，但错误既未结构化暴露，也未在 UI 中展示。与此同时，失败后旧订阅仍可能保留，进一步增加状态混乱风险。

```typescript
// 问题代码
export type AppshotState = {
    supported: boolean;
    platform: NodeJS.Platform;
    configuredHotkey: AppshotHotkey | null;
    isActive: boolean;
};

async setHotkey(hotkey: AppshotHotkey | null): Promise<AppshotState> {
    if (!this.isSupported()) {
        this.currentHotkey = null;
        return this.getState();
    }

    try {
        const result = await computerUseManager.appshotMonitorStart(hotkey);
        if (!result.started) {
            process.stderr.write(`[appshot] monitor failed to start: ${result.error ?? '(no message)'}\n`);
        }
        this.currentHotkey = hotkey;
    } catch (err) {
        process.stderr.write(`[appshot] monitor start error: ${String(err)}\n`);
        this.currentHotkey = null;
    }
    return this.getState();
}
```

**修复**：  
为 `AppshotState` 增加 `error` 字段，失败时不再“谎报成功”，而是将失败原因结构化返回给 renderer。只有在 daemon 确认 `started` 时才更新 `currentHotkey`；若 daemon 拒绝或不可达，则保留先前有效配置、写入 `lastError`，并主动清理订阅，避免保留失效监听。前端设置页据此显示 inline error，并在 AX 权限相关时提供打开系统设置入口。

```typescript
// 修复代码
export type AppshotState = {
    supported: boolean;
    platform: NodeJS.Platform;
    configuredHotkey: AppshotHotkey | null;
    isActive: boolean;
    error?: { code: string; message: string } | null;
};

private lastError: { code: string; message: string } | null = null;

getState(): AppshotState {
    return {
        supported: this.isSupported(),
        platform: process.platform,
        configuredHotkey: this.currentHotkey,
        isActive: this.unsubscribe != null && this.currentHotkey != null,
        error: this.lastError,
    };
}

async setHotkey(hotkey: AppshotHotkey | null): Promise<AppshotState> {
    if (!this.isSupported()) {
        this.currentHotkey = null;
        this.lastError = {
            code: 'unsupported_platform',
            message: 'Appshots requires macOS and the Alma Computer Use helper.',
        };
        return this.getState();
    }

    try {
        const result = await computerUseManager.appshotMonitorStart(hotkey);
        if (result.started) {
            this.currentHotkey = hotkey;
            this.lastError = null;
        } else {
            process.stderr.write(`[appshot] monitor failed to start: ${result.error ?? '(no message)'}\n`);
            this.lastError = {
                code: result.supported ? 'monitor_refused' : 'ax_not_granted',
                message: result.error ?? 'The Appshots hotkey monitor could not start.',
            };
            if (this.unsubscribe) {
                this.unsubscribe();
                this.unsubscribe = null;
            }
        }
    } catch (err) {
        const msg = err instanceof Error ? err.message : String(err);
        process.stderr.write(`[appshot] monitor start error: ${msg}\n`);
        this.lastError = { code: 'daemon_unreachable', message: msg };
        if (this.unsubscribe) {
            this.unsubscribe();
            this.unsubscribe = null;
        }
    }
    return this.getState();
}
```

---

### 问题 4: 在 Router 上下文之外调用 useNavigate / useLocation，导致白屏崩溃

**文件**: `src/hooks/useAppshotShortcut.ts`

**问题**：  
`useAppshotShortcut` 被挂载在 `AppContent` 中，而 `AppContent` 自身负责渲染 `<HashRouter>`。这意味着该 Hook 运行的位置实际上**在 Router 上下文之外**。原代码直接调用 `useNavigate()` 和 `useLocation()`，在运行时触发 React Router 错误：`useNavigate() may be used only in the context of a <Router> component`，从而导致页面白屏。

```typescript
// 问题代码
import { useEffect, useRef } from 'react';
import { useSetAtom } from 'jotai';
import { useLocation, useNavigate } from 'react-router-dom';

export function useAppshotShortcut(): void {
    const setPhase = useSetAtom(appshotPhaseAtom);
    const setPending = useSetAtom(pendingAppshotAtom);
    const navigate = useNavigate();
    const location = useLocation();
    const { settings } = useSettings();

    const targetRef = useRef<'new' | 'current'>('new');
    const locationRef = useRef(location);
    targetRef.current = settings?.appshots?.target ?? 'new';
    locationRef.current = location;

    useEffect(() => {
        if (!window.appshots) return;

        const offFired = window.appshots.onFired(({ requestId, capture }) => {
            setPhase({ phase: 'success', requestId });
            const target = targetRef.current;
            const path = locationRef.current?.pathname ?? '';
            if (target === 'new' && path.startsWith('/chat/')) {
                navigate('/');
            }
            setPending({
                requestId,
                capture,
            });
        });

        return () => {
            offFired();
        };
    }, [setPhase, setPending, navigate]);
}
```

**修复**：  
由于使用的是 `HashRouter`，直接操作 `window.location.hash` 即可触发 `hashchange`，由 React Router 内部监听并完成导航，无需在 Router 外部使用 Hook。修复方案避免了组件结构大调整，同时彻底绕开 Router context 边界问题。

```typescript
// 修复代码
import { useEffect, useRef } from 'react';
import { useSetAtom } from 'jotai';

function currentRoutePath(): string {
    const h = typeof window !== 'undefined' ? window.location.hash : '';
    if (!h) return '/';
    const stripped = h.startsWith('#') ? h.slice(1) : h;
    return stripped || '/';
}

function navigateToHashRoot(): void {
    if (typeof window === 'undefined') return;
    if (currentRoutePath() === '/') return;
    window.location.hash = '/';
}

export function useAppshotShortcut(): void {
    const setPhase = useSetAtom(appshotPhaseAtom);
    const setPending = useSetAtom(pendingAppshotAtom);
    const { settings } = useSettings();

    const targetRef = useRef<'new' | 'current'>('new');
    targetRef.current = settings?.appshots?.target ?? 'new';

    useEffect(() => {
        if (!window.appshots) return;

        const offFired = window.appshots.onFired(({ requestId, capture }) => {
            setPhase({ phase: 'success', requestId });
            const target = targetRef.current;
            const path = currentRoutePath();
            if (target === 'new' && path.startsWith('/chat/')) {
                navigateToHashRoot();
            }
            setPending({
                requestId,
                capture,
            });
        });

        return () => {
            offFired();
        };
    }, [setPhase, setPending]);
}
```

---

### 问题 5: Appshots 默认投递目标与主流用户路径不符，导致“功能正常但体验错误”

**文件**: `src/hooks/useAppshotShortcut.ts`, `src/components/settings/AppshotsSettings.tsx`, `src/types/index.ts`

**问题**：  
即便技术故障被修复，默认将 appshot 投递到“新线程”的产品默认值仍与用户主流场景冲突：大多数截图发生在用户已经处于某个对话线程中、并希望继续围绕当前窗口进行讨论时。原默认值会把截图送到新线程，形成“触发成功但落点错误”的体验问题，用户会误以为快捷键或路由仍存在异常。

```typescript
// 问题代码
// src/hooks/useAppshotShortcut.ts
const targetRef = useRef<'new' | 'current'>('new');
targetRef.current = settings?.appshots?.target ?? 'new';

// src/components/settings/AppshotsSettings.tsx
onUpdate({ appshots: { hotkey: hk, target: settings.appshots?.target ?? 'new' } });

<Select
    value={settings.appshots?.target ?? 'new'}
    onValueChange={value => {
        onUpdate({
            appshots: {
                ...
            }
        });
    }}
/>

// src/types/index.ts
/**
 * Where the captured shot lands:
 *   - 'new'     — always start a fresh thread (default; matches Codex,
 *                 which always opens a fresh hotkey window). Stops
 *                 appshots from accidentally piling into whatever
 *                 unrelated conversation happens to be open.
 *   - 'current' — drop into the currently-open chat thread.
 */
target?: 'new' | 'current';
```

**修复**：  
将默认值调整为 `'current'`，同时更新设置页文案、注释与 fallback 逻辑，使产品行为与大多数用户预期一致；仍保留 `'new'` 作为可选项以支持 Codex 风格工作流。

```typescript
// 修复代码
// src/hooks/useAppshotShortcut.ts
const targetRef = useRef<'new' | 'current'>('current');
targetRef.current = settings?.appshots?.target ?? 'current';

// src/components/settings/AppshotsSettings.tsx
onUpdate({ appshots: { hotkey: hk, target: settings.appshots?.target ?? 'current' } });

<Select
    value={settings.appshots?.target ?? 'current'}
    onValueChange={value => {
        onUpdate({
            appshots: {
                ...
            }
        });
    }}
/>

// src/types/index.ts
/**
 * Where the captured shot lands:
 *   - 'current' — drop into the currently-open chat thread (default;
 *                 most appshots are taken while the user is already
 *                 mid-conversation about the window they're inspecting).
 *   - 'new'     — always start a fresh thread, matching Codex's
 *                 dedicated hotkey-window UX.
 */
target?: 'new' | 'current';
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `465d6e36` | fix(appshots): unstall daemon — run CGEventTap on dedicated monitor thread |
| `f80c7f4b` | fix(appshots): surface setHotkey errors + prewarm daemon |
| `42415977` | fix(appshots): drop useNavigate — AppContent renders the Router |
| `6156bb4f` | fix(appshots): default target is now 'current' thread |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **热键设置卡顿/超时** | 严重 | 首次设置 Appshots 热键时可能出现 1~3 秒明显延迟，极端情况下触发 20 秒超时 |
| **快捷键不可用** | 严重 | 守护进程监控未成功 arm 时，实际不会收到快捷键事件，Appshots 无法触发 |
| **错误状态误导** | 高 | UI 可能显示热键已设置成功，但系统实际未开启监控，造成“已开启但没反应” |
| **白屏崩溃** | 严重 | 在特定路由/组件层次下触发 `useNavigate` 上下文错误，导致 React 应用白屏 |
| **截图落点不符合预期** | 中 | 默认送入新线程而非当前线程，打断用户正在进行的对话流程 |
| **权限问题不透明** | 高 | 未授予 Accessibility 权限时，缺乏明确提示与引导，用户无法自行定位原因 |

## 经验教训

### 1. 系统级事件监听必须遵循平台线程模型

`CGEventTap` 不是普通业务逻辑 API，它依赖底层 runloop、线程局部上下文和系统事件分发模型。将其放入“看起来异步”的队列并不等于满足平台要求。对接系统级能力时，必须先确认线程/消息循环/生命周期模型，再设计调用封装。

**行动项**: 为所有 macOS 原生桥接能力建立“线程与运行时要求清单”，代码评审时强制核对。

### 2. UI 状态绝不能先于底层真实状态“报成功”

本次问题中，用户最困惑的不是失败本身，而是“看上去成功、实际上失败”。服务层过早更新 `currentHotkey`，让设置页与真实系统状态分叉。对于涉及权限、守护进程、硬件/系统资源的能力，必须采用“底层确认成功后再提交状态”的策略。

**行动项**: 建立 IPC/daemon 交互规范：所有“设置成功”类接口必须返回结构化错误，并明确成功确认点。

### 3. Router Hook 的使用边界需要架构级约束

React Router Hook 只能在 Router context 内调用，这是框架硬约束。将功能 Hook 挂在应用壳层时，必须明确其上下文依赖；如果 Hook 需要在 Router 之外运行，应优先使用 URL/hash 这样的上下文无关机制，或重构挂载层级。

**行动项**: 为路由相关 Hook 增加架构注释和单元测试，防止在 Router 外误用 `useNavigate` / `useLocation`。

### 4. 产品默认值本身也会放大技术故障感知

“默认投递到新线程”不是代码 bug，但在故障恢复期，它让用户继续感知“功能不对劲”。默认值如果偏离高频使用路径，会放大任何边缘不稳定性。技术修复之后，仍需回到用户主流程验证体验闭环。

**行动项**: 对所有新功能默认值补充“主流用户路径”验证，而不是只验证“是否可配置”。

## 预防措施

### 短期
- [ ] 为 Appshots 热键配置流程添加集成测试，覆盖 daemon 冷启动、AX 权限缺失、daemon 不可达三种场景
- [ ] 为 `appshotMonitorStart` 增加启动耗时与失败原因日志，区分 tap 创建失败、权限失败、连接失败
- [ ] 在设置页增加更明确的状态文案：预热中、已启用、权限缺失、守护进程不可达
- [ ] 为 `useAppshotShortcut` 增加路由层 E2E 测试，验证在 `/#/chat/:id` 与 `/` 下均不会白屏

### 长期
- [ ] 抽象统一的 macOS 原生事件监听线程模型，将 runloop/thread ownership 封装为可复用基础设施
- [ ] 建立 daemon 能力的健康检查与预热框架，避免首次真实用户操作承担冷启动代价
- [ ] 设计统一的“配置状态机”：pending / ready / error / unsupported，禁止 UI 直接根据本地 optimistic 状态判断成功
- [ ] 将高风险用户路径（权限、守护进程、路由、首次启动）纳入发布前回归清单和自动化 E2E 套件

## 相关文档

- `computer-use/src/BareModifierMonitor.swift` - Appshots 快捷键守护进程与 CGEventTap 监控线程实现
- `electron/services/appshotService.ts` - Appshots 服务层状态管理、错误透出、daemon 预热
- `electron/main.ts` - 应用启动后预热 Appshots daemon
- `electron/preload.ts` - renderer 暴露 `prewarm` 与 Appshots IPC 接口
- `electron/electron-env.d.ts` - renderer 侧 `window.appshots` 类型定义
- `src/components/settings/AppshotsSettings.tsx` - Appshots 设置页 UI、预热提示、错误展示、默认投递位置
- `src/hooks/useAppshotShortcut.ts` - 快捷键触发后的前端状态更新与 HashRouter 路由跳转
- `src/types/index.ts` - Appshots 配置结构与 `target` 默认行为说明