# Postmortem: 个人运行任务与会话芯片界面修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-328 |
| **严重级别** | P2 - 中等 (用户体验缺陷，无数据安全问题) |
| **影响范围** | 使用 macOS/Electron 客户端中“个人运行任务列表”的用户；使用 iOS 客户端中“个人消息下会话芯片”的用户 |
| **发生时间** | 2026-11-04 ~ 2026-11-04 |
| **持续时间** | 约 15 秒（两次修复提交间隔；缺陷生命周期未单独记录） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故由两个相关的个人（Personal）功能界面缺陷组成：

1. **个人运行任务列表未能实时显示正在关注的 herdr 会话**  
   用户从个人对话中启动一个 herdr 会话后，该会话已经被个人代理（Personal Agent）关注（follow），但在“运行中任务”列表中却不会立即出现。只有在该会话停止，并且后续的一次 dispatch run 回报该会话后，它才会进入列表。结果用户刚启动一个任务时，列表看起来是空的，无法确认任务是否真的已开始运行。

2. **iOS 会话芯片（session chip）静默失效**  
   个人消息下方的会话芯片原本可以打开对应的 Alma 会话。但当 App 处于连接中（connecting）或离线（offline）状态时，芯片使用了 `.disabled(!app.status.isOnline)`，点击被静默吞掉，没有任何视觉提示，用户会认为芯片坏了或应用无响应。此外，当 run 已消失（404）或没有可打开的 thread 时，芯片直接被隐藏，用户无法区分“还在解析中”和“已经不可用”。

两个缺陷虽然不是数据安全问题，但都直接削弱了用户对任务状态和服务可用性的感知，属于 P2 级别体验事故。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 21:28:44 | fix(ios): session chip never fails silently (#455) | `52b4d62b` |
| 2026-11-04 21:28:59 | fix(personal): running tasks list shows the herdr chats Alma follows (#453) | `dd3cf2f0` |

## 根因分析

### 问题 1: 个人运行任务列表只返回 runs，未合并 herdr 关注会话

**文件**: `electron/personal/routes.ts`、`electron/herdr/index.ts`、`electron/herdr/watch.ts`

**问题**：  
`/api/personal/runs` 接口只返回 `listRuns(limit, kind)` 的结果，即个人代理自己的 run。从个人对话中交给 herdr 执行的任务虽然在 `HerdrTaskWatches` 中已经被关注，但这些关注记录没有作为“运行中任务”的一部分返回给客户端。客户端因此看不到刚启动的 herdr 会话，直到后续某个 dispatch run 回报它才出现。

```typescript
// 问题代码：routes.ts
export function registerPersonalRoutes(app: Application, agent: () => PersonalAgent | null): void {
    // ...
            res.json({ runs: need().listRuns(limit, kind), approvals: need().pendingApprovals() });
}
```

同时，`HerdrTaskWatches` 的变化（关注集合变化、状态变化）不会向个人代理通知，`HerdrService.statusChanged` 也没有触发任何客户端刷新。

```typescript
// 问题代码：watch.ts
constructor(
    private readonly file: string | null,
    private readonly now: () => number = Date.now
) {
    // ...
}

private save(): void {
    if (!this.file) return;
    // ...
}
```

```typescript
// 问题代码：index.ts
private statusChanged(change: HerdrStatusChange): void {
    // 仅处理标题命名等逻辑，不广播关注集合变化
}
```

**修复**：  
服务端将个人代理关注的 herdr 会话（`HerdrTaskWatches`）与 herdr 运行时内存快照结合，生成 `herdrChats` 列表，并作为 `/api/personal/runs` 响应的一部分返回。这样从个人对话启动的 herdr 会话会立即出现在运行任务列表中，状态和标题来自 herdr 的实时快照。当 herdr 不在线或未运行时，`herdrChats` 返回空数组，但不会将接口错误化。

```typescript
// 修复代码：routes.ts
export interface PersonalHerdrChat {
    paneId: string;
    status: string;
}

export function registerPersonalRoutes(
    app: Application,
    agent: () => PersonalAgent | null,
    herdrChats: () => PersonalHerdrChat[] = () => []
): void {
    // ...
            const runs = need().listRuns(limit, kind);
            let chats: PersonalHerdrChat[] = [];
            if (!kind) {
                try {
                    chats = herdrChats();
                } catch {
                    // 忽略错误，返回空列表
                }
            }
    // ...
}
```

`HerdrTaskWatches` 增加了变更回调 `onChange`，当关注集合或关注任务状态发生变化时，通过防抖 1 秒的 `followedChanged` 广播 `personal_state_changed`，客户端会重新拉取 `/api/personal/runs`，无需增加新的轮询。

```typescript
// 修复代码：watch.ts
constructor(
    private readonly file: string | null,
    private readonly now: () => number = Date.now,
    private readonly onChange?: () => void
) {
    // ...
}

private save(): void {
    this.onChange?.();
    if (!this.file) return;
    // ...
}
```

```typescript
// 修复代码：index.ts
private statusChanged(change: HerdrStatusChange): void {
    if (change.from !== change.to && this.watches.get(change.pane_id)) this.followedChanged();
    // ...
}

private followedChanged(): void {
    if (!this.options.onFollowedChange || this.followedTimer) return;
    this.followedTimer = setTimeout(() => {
        this.followedTimer = null;
        this.options.onFollowedChange?.();
    }, 1_000);
    this.followedTimer.unref?.();
}
```

最后，`followedChats` 将 `HerdrTaskWatch` 与 herdr 快照合并，按 `activeAt` 降序排列，返回当前仍然打开的已关注会话。

```typescript
// 修复代码：watch.ts
export function followedChats(watches: HerdrTaskWatch[], snapshot: unknown, online: boolean): FollowedHerdrChat[] {
    const s = snapshot as FollowedSnapshot | null;
    if (!online || !s?.panes) return [];
    const panes = new Map(s.panes.map(p => [p.pane_id, p]));
    const labels = new Map((s.workspaces ?? []).map(w => [w.workspace_id, w.label]));
    const out: FollowedHerdrChat[] = [];
    for (const w of watches) {
        const p = panes.get(w.paneId);
        if (!p) continue;
        const title = (p.turn_title || p.terminal_title_stripped || '').trim();
        out.push({
            paneId: w.paneId,
            workspace: (p.workspace_id && labels.get(p.workspace_id)) || w.workspace,
            agent: p.agent || w.agent,
            title: title || null,
            task: clip(w.task.split('\n').find(l => l.trim())?.trim() ?? '', 140),
            status: p.agent_status || 'unknown',
            cwd: p.cwd || null,
            startedAt: new Date(w.startedAt).toISOString(),
            activeAt: new Date(w.activeAt ?? w.startedAt).toISOString(),
        });
    }
    return out.sort((a, b) => b.activeAt.localeCompare(a.activeAt));
}
```

### 问题 2: iOS 会话芯片静默失败与不可用状态被隐藏

**文件**: `ios-native/Alma/Chat/MessageRow.swift`、`ios-native/Alma/Personal/PersonalSessionChip.swift`、`ios-native/Alma/Personal/PersonalSessionChip.swift`

**问题**：  
iOS 的个人消息下方只会为“能够打开会话”的引用展示芯片。当 App 正在连接或离线时，芯片即使有 threadId 也通过 `.disabled(!app.status.isOnline)` 禁用了点击，用户点击后完全无反应。更糟的是，对于 run 已消失、run 列表未加载完、run 没有 thread 等情况，芯片直接被隐藏，用户没有任何可见线索。

```swift
// 问题代码：PersonalSessionChip.swift
if let tid {
    Button {
        Haptics.selection()
        app.open(threadId: tid, push: true)
    } label: {
        label(title: title(tid), phase: phase)
    }
    .buttonStyle(.pressable)
    .disabled(!app.status.isOnline)
    .accessibilityElement(children: .ignore)
    .accessibilityLabel(Text(verbatim: "\(title(tid)), \(phase.label)"))
    .accessibilityHint(Text("Opens the session"))
}
```

```swift
// 问题代码：MessageRow.swift
let shown = app.map { app in sessionRefs.filter { app.personalRuns.threadId(for: $0) != nil } } ?? []
```

此外，`PersonalRunStore` 中的 `gone` 集合被标记为 `@ObservationIgnored`，当 Mac 返回 404 后，正在等待该结果的芯片不会自动切换到“不可用”状态。

```swift
// 问题代码：PersonalRunStore
@ObservationIgnored private var gone: Set<String> = []
```

**修复**：  
引入显式的 `PersonalSessionChipState` 四态模型：`open`、`offline`、`unavailable`、`resolving`。每个状态都有明确的 UI 行为：

- `open`：点击打开会话线程
- `offline`：保留芯片但降透明度，点击时发出警告触觉并内联显示 “Connecting to your Mac…” / “Your Mac is offline”
- `unavailable`：置灰并显示 “Unavailable”，不可点击
- `resolving`：不显示芯片，避免从灰色闪烁到实时的视觉跳动

```swift
// 修复代码：PersonalSessionChip.swift
enum PersonalSessionChipState: Equatable {
    case open(threadId: String)
    case offline
    case unavailable
    case resolving

    static func resolve(ref: PersonalSessionRef, run: BackgroundRun?, runsLoaded: Bool, runGone: Bool, status: ConnectionStatus) -> Self {
        if let tid = ref.threadId ?? run?.threadId {
            return status.isOnline ? .open(threadId: tid) : .offline
        }
        if run != nil || runGone || runsLoaded { return .unavailable }
        return status.isOnline ? .resolving : .offline
    }
}
```

`MessageRow` 不再过滤掉无 thread 的芯片，而是用该状态决定是否显示。

```swift
// 修复代码：MessageRow.swift
let shown = app.map { app in sessionRefs.filter { PersonalSessionChipState.of($0, in: app) != .resolving } } ?? []
```

最后，`gone` 集合由 `@ObservationIgnored` 改为可观察属性，并新增 `isGone(_:)`；当 404 结果返回时，等待中的芯片会立即变为“不可用”。

```swift
// 修复代码：PersonalRunStore
private var gone: Set<String> = []

func isGone(_ id: String?) -> Bool { id.map(gone.contains) ?? false }
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `dd3cf2f0` | fix(personal): running tasks list shows the herdr chats Alma follows (#453) |
| `52b4d62b` | fix(ios): session chip never fails silently (#455) |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **运行任务列表缺失** | 高 | 从个人对话启动的 herdr 会话在列表中长期不显示，用户无法确认任务是否已开始运行，可能重复发起任务 |
| **会话芯片点击无反应** | 高 | 连接中或离线时点击芯片被 `.disabled` 静默吞掉，用户误以为功能损坏或应用无响应 |
| **状态不可感知** | 中 | 无法区分“解析中”和“不可用”，芯片隐藏导致信息空白 |
| **离线提示缺失** | 中 | 用户不知道是 Mac 离线还是芯片本身有问题 |
| **状态更新延迟** | 低 | `gone` 集合观察被忽略，404 后芯片不会立即更新为 “Unavailable” |

## 经验教训

### 1. 任何可交互控件都不应静默失败

个人会话芯片使用 `.disabled(!app.status.isOnline)` 关闭交互，但没有任何提示。用户看到的仍是一个可点击外观的控件，点击后无反馈，这会直接造成“坏了”的认知。所有不可用状态都必须显式化，并通过视觉、触觉或文本提示告诉用户原因。

**行动项**:  
- 在 iOS 个人模块中审查所有 `.disabled` 使用，确保每个禁用状态都有对应的视觉降级和说明，或改为可点击的 hint。
- 为会话状态建立统一枚举，避免通过 `threadId == nil` 直接隐藏控件。

### 2. 派生列表必须合并本地持久化数据和远程实时快照

运行任务列表不能只依赖 run 数据。个人代理交给 herdr 的任务储存在 `HerdrTaskWatches` 中，这是本地持久化状态，应该与 herdr 的实时内存快照合并后返回。否则列表会依赖偶然的二次上报才能补全。

**行动项**:  
- `/api/personal/runs` 契约中明确 `herdrChats` 为派生数据源，即使 herdr 掉线也返回空数组而不是错误。
- 采用“关注集合变更 + 状态翻转 → 防抖广播 → 客户端重新拉取”的模式，而不是依赖轮询或二次事件。

### 3. 状态可观察性必须纳入响应式框架

`PersonalRunStore.gone` 被标记为 `@ObservationIgnored`，导致 404 结果返回后 UI 不会更新。状态影响 UI 时，不能为了避开观察循环而忽略观察注解，否则界面状态会不可预测地滞后。

**行动项**:  
- 审查 Swift 个人模块中所有 `@ObservationIgnored` 属性，确认其是否实际不参与 UI 渲染。
- 为 `PersonalRunStore` 添加状态变化测试，覆盖 404 到达时观察者确实触发更新。

## 预防措施

### 短期

- [ ] 为 `/api/personal/runs` 增加单元测试，验证 `herdrChats` 在有/无 herdr 快照、在线/离线、有/无关注集合时行为正确
- [ ] 为 `followedChats` 增加排序、状态映射、快照缺失等边界测试
- [ ] 为 `PersonalSessionChipState` 四个状态添加 SwiftUI 单元/快照测试
- [ ] 审查所有个人模块中 `.disabled` 与隐藏控件，列出静默失败点并修复
- [ ] 在 `PersonalHomeView` 和 `PersonalRunsView` 中加入 `herdrChats` 拉取失败日志

### 长期

- [ ] 建立统一的 personal/herdr 任务状态词汇表，后续状态扩展在同一点修改，避免 iOS 与 Electron 各自演化
- [ ] 将 herdr 关注集合变更通知抽象为正式事件总线，替代直接回调 + 手动防抖
- [ ] 在 iOS 端使用快照测试或 UI 测试覆盖 `PersonalSessionChip` 的所有运行态与连接态组合
- [ ] 对 Electron 个人运行任务列表增加 E2E 测试，覆盖“启动 herdr 会话后列表立即可见”的场景

## 相关文档

- `electron/herdr/index.ts` - 负责 `HerderService.followed()`、`followedChanged()` 和导出 `followedHerdrChats()`
- `electron/herdr/watch.ts` - `HerdrTaskWatches` 增加 `onChange`，新增 `FollowedHerdrChat` 与 `followedChats()`
- `electron/herdr/watch.test.ts` - 测试关注会话列表、排序和变更回调
- `electron/personal/personalAgent.ts` - 新增 `notifyChanged()` 广播个人状态变更
- `electron/personal/routes.ts` - `/api/personal/runs` 返回 `herdrChats`
- `electron/server.ts` - 将 `followedHerdrChats` 注入个人路由
- `ios-native/Alma/Personal/PersonalAgentAPI.swift` - iOS 端个人 API 客户端合并 runs 与 followed chats
- `ios-native/Alma/Personal/PersonalHomeView.swift` - 个人首页运行任务列表合并展示
- `ios-native/Alma/Personal/PersonalRunsView.swift` - 运行任务视图适配 `PersonalTask`
- `ios-native/Alma/Chat/MessageRow.swift` - 会话芯片显示策略由 `threadId` 过滤改为状态过滤
- `ios-native/Alma/Personal/PersonalSessionChip.swift` - 新增 `PersonalSessionChipState`，重构芯片交互与展示
- `ios-native/AlmaTests/PersonalSessionChipTests.swift` - 会话芯片四态解析和点击行为单元测试