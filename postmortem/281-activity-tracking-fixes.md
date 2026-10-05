# Postmortem: 活动追踪功能修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-281 |
| **严重级别** | P2 - 中等（用户体验与 macOS 系统集成缺陷） |
| **影响范围** | macOS 上开启活动追踪器且 Chrome 位于前台的用户；所有看到活动面板实时工具卡片（LiveDeck）的用户 |
| **发生时间** | 2026-10-04 ~ 2026-10-05 |
| **持续时间** | 约 12 小时 13 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个相互独立但都影响活动追踪功能体验的问题。

第一个问题出现在 macOS 27.2 上。当用户开启活动追踪器（Activity Recorder）且 Chrome 位于前台时，Dock 中大约每 12 秒会闪烁一次 Alma 图标。根因是 Alma 进程环境的 `__CFBundleIdentifier=com.yetone.alma` 被所有子进程继承，而活动追踪器每次轮询浏览器标签页都会启动一个新的 `osascript` 进程。在 macOS 27 中，每个由 recorder 派生的 `osascript` 都会以 Alma 的身份向 LaunchServices 登记为前台应用，导致 Dock 图标反复闪烁，同时 `launchservicesd` 日志中每次都会记录一条 `CHECKIN` 为 `com.yetone.alma` 的记录。该问题由 Discord 用户 Han_tiv 在 0.4.161 / macOS 27.2 环境报告。

第二个问题出现在活动面板的实时工具卡片组（LiveDeck）。该组件为了让底部锚定的线程在卡片切换时保持稳定，曾经设计为所有卡片都使用同一个高度，即“迄今发出的最高卡片高度”。这导致当一张很短的一行卡片出现在一段较长的 thinking 模块之后时，短卡片会被放进一个很高的空容器中，表现为工具/思考区域周围出现大量空白，被用户视为渲染错误。该问题同样来源于 Discord 用户反馈。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-04 22:17 | 修复活动面板卡片高度：卡片自适应内容，消除高大空盒 | `29d60a55` |
| 2026-10-05 10:30 | 修复活动追踪器浏览器标签读取：使用长驻后台 helper 替代每 12 秒一次的 osascript，消除 Dock 图标闪烁 | `950bcf05` |

## 根因分析

### 问题 1: 每次浏览器轮询派生新 osascript，子进程继承 Alma 的 Bundle ID 导致 Dock 图标闪烁

**文件**: `electron/services/activityRecorderService.ts`, `electron/services/browserAppleScript.ts`, `electron/services/focusedWindowProbe.ts`, `electron/services/settingsWindowLocator.ts`

**问题**：活动追踪器在轮询浏览器标签页时，每次都会调用 `runAppleScript`，而该函数会通过 `spawn` 启动一个新的 `osascript` 进程。由于未清理环境变量，子进程继承了 `__CFBundleIdentifier=com.yetone.alma`。macOS 27 的 LaunchServices 会根据这个环境变量把每个子进程都登记为 Alma 应用。轮询间隔默认为 12 秒，因此每 12 秒就会有一个新的 `osascript` 以 Alma 身份“check in”为前台应用，导致 Dock 中 Alma 图标闪烁。

原始轮询代码路径如下：

```typescript
// electron/services/activityRecorderService.ts
// 问题代码：每次轮询都直接启动新的 osascript
const output = await runAppleScript(script, BROWSER_POLL_TIMEOUT_MS);
```

**修复**：引入一个长驻的后台 helper 进程来执行浏览器 AppleScript，而不是每次轮询都启动新的 `osascript`。该 helper 由 `swiftc` 编译，使用 `NSApplication.shared.setActivationPolicy(.prohibited)` 保持后台运行，只向 LaunchServices 登记一次。如果 `swiftc` 不可用，则回退到 `osascript`。同时，所有从 Alma 派生的 helper 进程都会通过 `helperEnv()` 显式删除 `__CFBundleIdentifier`，避免被 LaunchServices 误登记。

修复后的轮询路径：

```typescript
// electron/services/activityRecorderService.ts
// 修复代码：根据 runner 类型选择长驻 helper 或 osascript
const runner = this.browserScriptRunner;
if (!runner) return;

const output = runner === 'osascript'
    ? await runAppleScript(script, BROWSER_POLL_TIMEOUT_MS)
    : await runner.run(script, BROWSER_POLL_TIMEOUT_MS);
```

新增的环境清理函数：

```typescript
// electron/services/browserAppleScript.ts
/**
 * Environment for helpers spawned from Alma. LaunchServices registers an
 * unbundled executable under `__CFBundleIdentifier` when it has one, and Alma
 * passes its own id down — so every osascript would check in as Alma.
 */
export function helperEnv(): NodeJS.ProcessEnv {
    const env = { ...process.env };
    delete env.__CFBundleIdentifier;
    return env;
}
```

新增的 `AppleScriptHelper` 类负责驱动编译后的 Swift 二进制文件，一次只允许一个脚本执行：

```typescript
// electron/services/browserAppleScript.ts
export class AppleScriptHelper {
    run(script: string, timeoutMs: number): Promise<string> {
        if (this.pending) return Promise.reject(new Error('AppleScript helper is busy'));
        const proc = this.ensureProcess();
        return new Promise((resolve, reject) => {
            const timer = setTimeout(() => {
                this.settle(new AppleScriptTimeoutError(`AppleScript timed out after ${timeoutMs}ms`));
                this.stop();
            }, timeoutMs);
            this.pending = { resolve, reject, timer };
            proc.stdin.write(`${Buffer.from(script, 'utf-8').toString('base64')}\n`);
        });
    }

    private ensureProcess(): ChildProcessWithoutNullStreams {
        if (this.proc) return this.proc;
        const proc = spawn(this.binaryPath, [], { env: helperEnv() });
        // ... stdout/stderr/exit 处理 ...
        this.proc = proc;
        return proc;
    }
}
```

此外，`focusedWindowProbe.ts` 和 `settingsWindowLocator.ts` 中派生的 helper 进程也统一使用 `helperEnv()`，不再继承 `__CFBundleIdentifier`。

### 问题 2: LiveDeck 卡片高度只增不减，内容自适应失效导致高空白盒

**文件**: `src/components/ai-elements/activity-segment.tsx`

**问题**：`LiveDeck` 组件使用单一 `height` 状态来表示整个卡组的高度，并且该状态只会增长：

```typescript
// 问题代码：单一 height 状态，只增不减
const [height, setHeightRaw] = useState(() => segmentDeckHeight.get(segmentKey) ?? 0);
const heightRef = useRef(height);

const measure = () => {
    const cap = uncapped ? Infinity : Math.min(220, Math.max(150, Math.round(window.innerHeight * 0.28)));
    const needed = Math.ceil(content.offsetHeight) + 22;
    const next = Math.max(heightRef.current, Math.min(cap, needed));
    if (next !== heightRef.current) {
        heightRef.current = next;
        segmentDeckHeight.set(segmentKey, next);
        setHeightRaw(next);
    }
    // ...
};
```

每张卡片都使用这个统一的 `height`：

```typescript
// 问题代码：所有卡片使用同一 height
style={{ top: DECK_PEEK - depth * 6, left: depth * 12, right: depth * 12, height, zIndex: DECK_DEPTH - depth }}
```

这导致一张短卡片（例如一行 Bash 工具）在长 thinking 卡片之后出现时，会被强制放入与最高卡片等高的容器中，形成高空白盒。原始注释声称“a one-line card after a long thought never sits in a tall empty box”，但实际实现并没有做到这一点。

**修复**：将“卡片自身内容高度”与“卡组占位高度”解耦为两个独立状态：

```typescript
// 修复代码：cardHeight 为当前卡片内容高度，footprint 为历史高水位
const [cardHeight, setCardHeight] = useState(0);
const [footprint, setFootprintRaw] = useState(() => segmentDeckHeight.get(segmentKey) ?? 0);
const footprintRef = useRef(footprint);
```

测量逻辑不再让所有卡片高度只增不减，而是仅更新当前卡片的 `cardHeight`，并在必要时更新高水位 `footprint`：

```typescript
// 修复代码：卡片高度与 footprint 分别更新
const card = Math.min(cap, Math.ceil(content.offsetHeight) + 22);
setCardHeight(card);
if (card > footprintRef.current) {
    footprintRef.current = card;
    segmentDeckHeight.set(segmentKey, card);
    setFootprintRaw(card);
}
```

卡片样式改为使用 `cardHeight`：

```typescript
// 修复代码：每张卡片使用自己的 cardHeight
style={{ top: DECK_PEEK - depth * 6, left: depth * 12, right: depth * 12, height: cardHeight, zIndex: DECK_DEPTH - depth }}
```

容器高度在实时运行期间使用 `Math.max(footprint, cardHeight)`，先保持历史高水位，避免底部锚定的线程发生跳动；1.2 秒后缓动到当前卡片高度，避免下方内容长期处于空白下方。非实时状态下容器高度即为卡片自身高度：

```typescript
// 修复代码：容器高度根据 live 状态动态决定
<div
    className="relative mt-1.5 mb-1 transition-[height] duration-300 ease-out"
    style={{ height: (live ? Math.max(footprint, cardHeight) : cardHeight) + DECK_PEEK }}
    data-activity-deck
>
```

该修复通过“footprint 充当减震器，而不是永久占位”的方式，在保持流式更新稳定性的同时，让卡片真正适配自身内容。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `950bcf05` | fix(activity-recorder): read the browser tab through one background helper instead of an osascript every 12 seconds (Discord #bug-report: Han_tiv, 0.4.161 / macOS 27.2 — with the recorder on and Chrome in front, an Alma icon flashes in the Dock about every 12 seconds; launchservicesd logs a CHECKIN as com.yetone.alma for each recorder-spawned osascript) |
| `29d60a55` | fix(activity): deck cards fit their content, no tall empty boxes |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **Dock 图标闪烁** | 中 | macOS 27.2 用户开启活动追踪器且 Chrome 在前台时，Dock 每约 12 秒闪烁一次 Alma 图标，干扰正常工作流 |
| **系统日志污染** | 低 | `launchservicesd` 每次轮询记录一条 `CHECKIN` 为 `com.yetone.alma`，造成日志噪音，增加问题排查难度 |
| **视觉渲染问题** | 中 | 活动面板实时工具卡片在短内容场景下出现高空白盒，工具/思考区域周围存在大量空白，被用户视为渲染 bug |
| **阅读体验下降** | 低 | 空白盒可能将下方内容推远，影响用户阅读实时输出时的连贯性和专注度 |

## 经验教训

### 1. 子进程环境变量继承可能引发系统级副作用

macOS 的 LaunchServices 会读取 `__CFBundleIdentifier` 来识别进程身份。Alma 的 bundle id 被所有子进程继承，导致游离的可执行文件被误登记为 Alma 应用。对于从 GUI 应用派生的任何子进程，必须显式清理可能影响系统集成的环境变量。

**行动项**: 审查所有 `spawn`/`exec`/`execFile` 调用，确保所有 helper 进程统一使用 `helperEnv()` 或等效函数清理 `__CFBundleIdentifier` 等敏感变量。

### 2. 高频轮询任务应优先使用长驻后台进程

每次轮询都启动新进程既浪费资源，又可能触发系统级副作用。对于周期性的 OCR、AppleScript 等调用，应在服务生命周期内复用同一个后台 helper 进程，仅在其崩溃、超时或不可用后重建。

**行动项**: 为浏览器轮询、前台窗口探测、设置窗口定位等高频子进程调用建立统一的长驻 helper 管理模式，包括编译、缓存、环境清理、超时恢复和并发控制。

### 3. UI 布局组件应区分“内容尺寸”与“占位尺寸”

`LiveDeck` 曾经将卡片内容高度与卡组容器高度混为一体，导致高度只增不减，牺牲了内容自适应能力。在需要既保持布局稳定又允许内容自适应的场景中，应将“内容固有尺寸”与“布局占位/高水位”解耦。

**行动项**: 对动画/布局组件进行审查，明确区分 `contentSize` 与 `footprint`，避免使用单一且只增不减的状态来同时服务两个目标。

## 预防措施

### 短期

- [ ] 在 macOS 27.x 环境中复现并验证 Dock 图标不再闪烁，且 `launchservicesd` 不再为轮询记录 `CHECKIN`
- [ ] 为 `AppleScriptHelper` 补充集成测试，覆盖多脚本运行、错误传递、超时恢复、并发拒绝等场景
- [ ] 为 `LiveDeck` 添加 UI 回归测试：长 thinking 块后接短工具卡片，断言卡片高度与内容匹配
- [ ] 审查所有 `spawn`/`exec` 子进程的环境变量继承，统一使用 `helperEnv()`

### 长期

- [ ] 建立统一的子进程 helper 管理框架，统一处理编译、缓存、生命周期、环境清理、超时重建
- [ ] 将 `browserAppleScript`、`focusedWindowProbe`、`settingsWindowLocator` 等 AppleScript 调用全部迁移到长驻 helper
- [ ] 在 CI 中增加 macOS 27 的 LaunchServices/Dock 集成测试，覆盖高频子进程派生场景
- [ ] 对活动面板等核心 UI 组件引入视觉回归测试，防止空白盒、布局跳变等问题回归

## 相关文档

- `electron/services/activityRecorderService.ts` - 活动追踪主服务，浏览器轮询调度、helper 生命周期管理
- `electron/services/browserAppleScript.ts` - 浏览器 AppleScript 脚本，新增 `AppleScriptHelper`、`helperEnv`、`BROWSER_TAB_SWIFT_SOURCE`
- `electron/services/browserAppleScript.test.ts` - helper 单元测试，覆盖多脚本运行、错误传递、超时恢复、并发拒绝
- `electron/services/focusedWindowProbe.ts` - 前台窗口探测，修复后不再继承 `__CFBundleIdentifier`
- `electron/services/settingsWindowLocator.ts` - 设置窗口定位，修复后不再继承 `__CFBundleIdentifier`
- `src/components/ai-elements/activity-segment.tsx` - 活动面板 `LiveDeck` 组件，卡片内容高度与占位高度解耦