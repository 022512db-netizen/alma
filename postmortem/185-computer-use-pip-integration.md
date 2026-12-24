# Postmortem: 计算机使用功能的画中画集成修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-185 |
| **严重级别** | P1 - 高 (核心功能完全阻塞) |
| **影响范围** | 所有通过 AI 代理使用 Computer Use 工具的用户；所有依赖画中画功能观察桌面自动化的用户 |
| **发生时间** | 2026-08-05 |
| **持续时间** | 约 1 小时 (从首次修复到全部修复) |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故由两个相互独立的缺陷共同组成，导致 Computer Use 功能在实际代理工作流中完全不可用，且画中画（Picture-in-Picture, PIP）监控面板从未生效。

1. **代理工具路径阻塞**：Computer Use 的 Swift 守护进程使用串行队列处理客户端连接，Electron 主进程的持久连接一旦建立便独占队列，导致 AI 代理使用的 MCP 服务器（同一守护进程的新客户端）永远无法获得服务。所有通过代理发起的桌面操作（如 `launch_app`、`get_app_state`、`press_key`）均因超时而失败，而同样的请求通过 Electron 内置的 HTTP 路由却能正常返回，这种不对称性使得问题在常规测试中未被发现。
2. **画中画从未在代理操作时自动打开**：旧版 PIP 仅通过 Alma Express 中间件拦截 HTTP 路由来触发，但 MCP 服务器通过独立的 Unix 套接字直接与守护进程通信，完全绕过了 Express 层，因此代理活动从未被感知，PIP 面板从未自动弹出。
3. **捕获泵与代理竞争共享资源**：后台截图泵以 6 fps 的高频率循环截取屏幕，与代理的 AX 遍历共享同一个守护进程实例，高帧率截图任务抢占了代理所需的系统资源，导致代理动作变慢甚至停滞。
4. **空闲超时过短**：PIP 会话在 25 秒无操作后即自行关闭，对于需要较长思考时间的代理操作，经常在任务中途被终止并丢失当前应用划定范围。
5. **设置开关完全失效**：UI 设置中的“画中画预览”开关从未生效：主进程未读取 `computerUsePipEnabled` 配置，且点击切换时 POST 到旧路由 `/api/computer-use/pip/*`（该路由已随旧版 PIP 一同删除）。用户无论开启或关闭开关，PIP 的行为没有任何改变。

上述缺陷组合意味着：当用户真正通过 AI 代理使用 Computer Use 功能时，所有工具调用均超时失败，且没有任何可视化反馈，功能完全瘫痪。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-05 22:38 | 修复 PIP 设置开关的读写，使其正确控制新 PIP 栈 | `02214623` |
| 2026-08-05 23:47 | 修复代理工具路径阻塞，并完成 PIP 与代理通路连接 | `c5a3ac1a` |

## 根因分析

### 问题 1: 串行 HandleQueue 导致多客户端服务垄断

**文件**: `computer-use/src/Daemon.swift`

守护进程的 `serve()` 是一个长期运行的、针对每个客户端连接的读取循环，它被派发到串行队列上执行。Electron 主进程在启动时建立一条持久连接，这条连接便永久占用了该串行队列。此后任何其他客户端（如 MCP 服务器、CLI 工具）虽然能成功连接到 Unix 套接字，但它们的 `serve()` 调用永远得不到 CPU 时间，所有请求均超时。

```swift
// 问题代码
private let handleQueue = DispatchQueue(label: "com.yetone.alma.cu.handle")
// 默认就是串行队列，serve() 是一个无限读取循环 —— 第一个客户端的连接
// 永远占用该队列，其他客户端全部饿死
```

```swift
// 修复代码
// 将队列设为并发，允许多个 serve() 实例同时运行
private let handleQueue = DispatchQueue(
    label: "com.yetone.alma.cu.handle",
    attributes: .concurrent
)
```

**影响**：代理的 Computer Use 工具路径完全阻塞。`launch_app` 从修复前的 20 秒超时变为 0.22 秒；`get_app_state`、`press_key` 等其他操作也恢复正常。

---

### 问题 2: MCP 服务器未通知 PIP 活动

**文件**: `electron/mcp-servers/computer-use.ts`

MCP 服务器通过自己的 Unix 套接字与守护进程通信，完全绕过 Alma 的 Express 中间件（此后端中间件原本负责在每次操作后弹起 PIP）。因此，当代理执行真实桌面操作时，PIP 从未被激活。

**修复**：在所有修改性操作（非只读）经过的 `gated()` 函数中增加 `notePipActivity()` 调用，主动向 Alma 的 `/api/pip/computer-use-activity` 路由 POST 活动通知。

```typescript
// 新增的 PIP 通知函数
async function notePipActivity(entry: {
    toolName: string;
    bundle?: string;
    pid?: number;
}): Promise<void> {
    try {
        await fetch(`${ALMA_API}/api/pip/computer-use-activity`, {
            method: 'POST',
            headers: { 'content-type': 'application/json' },
            body: JSON.stringify({
                tool_name: entry.toolName,
                bundle: entry.bundle,
                pid: entry.pid,
            }),
        });
    } catch {
        // PIP 只是辅助功能，绝不影响动作本身
    }
}

// 在 gated() 中调用
// 这是每个修改性操作唯一的阻塞点，确保 PIP 能被激活
void notePipActivity({ toolName, bundle: args.bundle, pid: args.pid });
```

同时在 `electron/server.ts` 中添加了对应的 Express 路由处理该请求，并引入独立模块 `computerUseActivityClock.ts` 解耦 PIP 逻辑与捕获泵之间的循环依赖。

```typescript
// server.ts 新增路由
this.app.post('/api/pip/computer-use-activity', async (req, res) => {
    try {
        const { noteComputerUseActivity } = await import('./pip/computerUsePip');
        noteComputerUseActivity({
            bundle: typeof req.body?.bundle === 'string' ? req.body.bundle : undefined,
            pid: typeof req.body?.pid === 'number' ? req.body.pid : undefined,
        });
        res.json({ ok: true });
    } catch (error: any) {
        res.status(500).json({ error: error?.message || 'pip activity failed' });
    }
});
```

---

### 问题 3: 截图泵与代理竞争导致资源饥饿

**文件**: `electron/pip/pipFrameSources.ts`

截图泵原本以 6 fps 的高频率运行，而屏幕截图与代理需要的 AX（无障碍）遍历共享同一个 Swift 守护进程。高速截图不断占用守护进程，导致代理自己的自动化操作变慢。

**修复**：降低截图频率至 3 fps，并在每次代理动作后主动让出 1.2 秒窗口，让代理充分使用守护进程。通过在 `computerUseActivityClock.ts` 中记录最后一次动作时间，截图循环在时间窗口内直接跳过。

```typescript
// 修复前
const COMPUTER_FPS = 6;

// 修复后
const COMPUTER_FPS = 3;  // 降低帧率
// 新增让出窗口常量
const YIELD_TO_ACTION_MS = 1_200;

// 在截图循环中
// 如果距离上次操作不足 YIELD_TO_ACTION_MS，则跳过本次采集
if (msSinceLastComputerUseAction() < YIELD_TO_ACTION_MS) return;
```

---

### 问题 4: 空闲超时过短导致会话过早终止

**文件**: `electron/pip/computerUsePip.ts`

原空闲关闭时间设为 25 秒，这在代理进行复杂规划或某个动作因偶发延迟而执行较慢时，会导致 PIP 在任务中途关闭，同时丢失对当前操作应用的范围定位（例如，用户指定在 Finder 中操作，会话关闭后再打开会丢失该范围）。

**修复**：将空闲超时延长至 90 秒，为代理提供充足的思考和重试时间。

```typescript
// 修复前
const IDLE_CLOSE_MS = 25_000;

// 修复后
const IDLE_CLOSE_MS = 90_000;
```

---

### 问题 5: PIP 设置开关完全失效

**文件**: `electron/pip/computerUsePip.ts`, `src/components/settings/ComputerUseSettings.tsx`, `src/types/index.ts`

`computerUsePipEnabled` 设置项虽然存在于 UI 中，但存在三个断裂：
- 主进程 `computerUsePip.ts` 从未读取数据库设置，只依赖内存中的一个局部变量 `enabled`（且未与设置同步）。
- UI 中的切换函数将设置值以无类型的 `Record` 方式存入，导致主进程无法获取。
- UI 切换时额外发送的 fetch 请求命中旧路由 `/api/computer-use/pip/*`（已随旧版 PIP 删除），即使设置保存成功，也无法即时控制面板。

**修复**：
1. 移除局部变量 `enabled`，改为在每次调用 `isComputerUsePipEnabled()` 时从数据库实时读取，默认值 `true`（未设置时默认开启，保证现有安装的用户面板能正常工作）。
2. 在 `AppSettings` 类型中正式定义 `computerUsePipEnabled?: boolean` 字段，UI 可直接读写。
3. UI 关闭开关时立即通过 `/api/pip/invalidate` 销毁当前 PIP 面板，实现即时反馈。

```typescript
// computerUsePip.ts 修复后
export function isComputerUsePipEnabled(): boolean {
    try {
        const s = databaseService.getSettings();
        if (!s?.settingsData) return true;
        return JSON.parse(s.settingsData)?.computerUsePipEnabled !== false;
    } catch {
        return true; // 解析失败时默认开启
    }
}

// noteComputerUseActivity 中
if (!isComputerUsePipEnabled()) return;
```

```typescript
// ComputerUseSettings.tsx 修复后
// 直接通过 settings 字段读取，未设置时视为开启
const pipEnabled = settings.computerUsePipEnabled !== false;

// 关闭时立即调用新路由销毁面板
if (!v) {
    await cuFetch('/api/pip/invalidate', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id: 'computer:desktop' }),
    });
}
```

```typescript
// types/index.ts 添加正式字段
export interface AppSettings {
    // ...
    computerUsePipEnabled?: boolean; // 未设置 = 开启
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `02214623` | 修复 PIP 设置开关读取逻辑与 UI 联动，使画中画控制立即生效 |
| `c5a3ac1a` | 修复代理工具路径阻塞、连通 PIP 与 MCP 通路、降低截图频率并延长空闲超时 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能不可用** | 严重 | 所有通过 AI 代理触发的 Computer Use 动作（启动应用、按键、获取状态）均超时失败 |
| **监控缺失** | 高 | 代理实际操控桌面时画中画面板从未弹出，用户无法观察操作过程 |
| **操作卡顿** | 中 | 6fps 截图循环与代理激烈竞争，导致自动化动作缓慢、响应迟钝 |
| **任务中断** | 中 | 25 秒空闲即关闭会话，代理仍在思考时面板消失，丢失应用焦点 |
| **设置控制无效** | 低 | 用户无法通过开关关闭画中画，功能始终开启（即使面板因其他 Bug 未显示） |

## 经验教训

### 1. 串行队列不能用于长期存在的连接

当服务需要同时服务多个长连接客户端时，必须使用并发队列。任何串行化（包括单线程循环）都会导致后续客户端完全饿死，且此类 Bug 极难通过仅使用已有连接（如 Electron 主进程）的测试发现。

**行动项**：审查所有网络服务、本地 IPC 服务的派发模型，确保不会因为某个长期连接而阻塞其他客户端。

### 2. 跨进程通信通路必须显式接合

MCP 服务器独立于 Express 路由体系，之前通过 HTTP 中间件实现的 PIP 触发逻辑在代理通路中遗漏，根源在于没有将“监控”与“动作执行”强制绑定在同一个代码路径上。应在最底层的操作 gating 点统一触发副作用。

**行动项**：为所有全局效应（日志、监控、UI 反馈）建立“副作用必须从执行点主动发射”的设计原则，禁止依赖通信层中间件恰巧覆盖的可能性。

### 3. 共享资源的访问需要主动让行

同一守护进程同时用于高频截图和代理自动化时，必须考虑任务优先级。高频率但低优先级的辅助任务（如图像采集）若不主动让路，会严重影响主任务（代理动作）的延迟。

**行动项**：为后台轮询类任务设计优先级机制，例如根据核心工作负载动态调整频率或暂停。

### 4. 软件开关必须端到端验证

一个 UI 设置项从界面到实际控制链路包括：前端状态、持久化存储、主进程读取和应用。任何一环缺失都会使开关彻底失效。必须建立端到端的设置项测试用例，覆盖读写和即时生效。

**行动项**：增加设置项的集成测试，特别是那种因路由变更或重构而被遗留的旧开关。

## 预防措施

### 短期

- [ ] 增加 Computer Use 代理路径的集成测试，验证 MCP 工具调用和 PIP 弹出。
- [ ] 审查所有长连接服务的队列设置，消除潜在的串行独占问题。
- [ ] 为所有设置项添加端到端测试，确保切换即生效。

### 长期

- [ ] 建立“副作用注入点”模式，任何操作进入共享执行门时，统一派发日志、监控、PIP 信号。
- [ ] 实现基于上下文优先级的后台任务速率自适应机制。
- [ ] 将 Computer Use 守护进程改造为支持多客户端并发的服务模型，彻底避免资源饥饿。

## 相关文档

- `computer-use/src/Daemon.swift` - 守护进程队列模型修改（串行→并发）
- `electron/mcp-servers/computer-use.ts` - MCP 服务器新增 PIP 通知与 gated 改造
- `electron/pip/computerUseActivityClock.ts` - 新增活动时钟模块，解耦依赖
- `electron/pip/computerUsePip.ts` - PIP 空闲超时延长及设置读取逻辑
- `electron/pip/pipFrameSources.ts` - 截图频率降低与让行窗口
- `electron/server.ts` - 新增 `/api/pip/computer-use-activity` 路由
- `electron/tools/computerUseManager.ts` - 完善 shot 方法类型
- `src/components/settings/ComputerUseSettings.tsx` - UI 开关逻辑修复
- `src/types/index.ts` - 增加 `computerUsePipEnabled` 正式类型字段