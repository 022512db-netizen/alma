# Postmortem: iOS 会话界面性能修复（待机发热与列表卡顿）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-331 |
| **严重级别** | P2 - 中等（性能与功耗问题） |
| **影响范围** | 所有使用 iOS 原生 Alma 会话列表、个人主页、消息行状态点、Alma 呼吸/思考动画的用户；后台会话数量较大时列表卡顿尤其明显 |
| **发生时间** | 2026-11-04（修复提交时间 23:06:37 ~ 23:31:08 +0800） |
| **持续时间** | 约 25 分钟（两个修复提交的时间跨度；实际用户影响自相关代码上线后持续） |
| **修复 Commits** | 2 个 |

## 事故描述

iOS 原生 Alma 在两类场景下出现明显性能问题：

1. **待机发热与耗电**：当 Alma 处于空闲状态时，主页头部和列表中的 Alma 脸部动画仍以 60fps 持续重绘，每一帧都进行 2D 重绘、GPU 回读、纹理上传和 mipmap 重建。运行中/生成中的状态点通过 SwiftUI `repeatForever` 动画呼吸，会以 60–120fps 的速度持续触发 SwiftUI 重渲染，持续数小时。herdr 工作指示器、ThinkingOrb 和 shimmer 等效果同样未限制帧率，导致 CPU/GPU 长时间高负载，设备发热明显、续航下降。

2. **聊天列表卡顿**：`ThreadsView` 在渲染每一行时都重复调用 `filtered.first`，而 `filtered` 每次都会遍历所有聊天，并解析每条聊天元数据中的后台运行标记。这形成了 O(n²) 渲染路径。当存在数百个后台会话、聊天总数达到约 2000 条时，每次点击列表都会导致约 3.7 秒的卡顿。

该问题未造成数据损坏或崩溃，但显著影响交互流畅度、设备温度和电池续航，因此定级为 P2。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 23:06:37 +0800 | 发布聊天列表卡顿修复：将 ForEach 内的重复过滤/首项查找改为每次渲染计算一次；`isBackgroundRun` 改为解码时读取一次；新增 2000 条聊天渲染性能测试 | `8f54d2fb` |
| 2026-11-04 23:31:08 +0800 | 发布待机发热修复：限制 TimelineView 帧率、用 Core Animation 实现呼吸点、将可变状态读取隔离到子视图、缓存 runs 图标、停止无观察者时的轮询 | `33d50980` |

## 根因分析

### 核心问题：SwiftUI 渲染路径中的高频无节制动画与重复计算

本次事故由两类相互放大的问题组成：

- **渲染频率失控**：SwiftUI 的 `TimelineView(.animation)` 和 `repeatForever` 动画没有帧率预算，默认跟随显示刷新率，导致空闲界面仍然以 60–120fps 持续重绘。
- **渲染路径中存在 O(n²) 重复计算**：列表视图在每一行内重新计算 `filtered.first`，而 `filtered` 又依赖每条聊天的 JSON 元数据解析，导致渲染耗时随聊天数量平方级增长。

下面是具体问题分解。

---

### 问题 1：`ThreadsView` 在 `ForEach` 内重复计算 `filtered.first`，导致 O(n²) 渲染

**文件**: `ios-native/Alma/Threads/ThreadsView.swift`

**问题**：  
`filtered` 本身会遍历全部聊天，并读取每条聊天的 `isBackgroundRun`，其中涉及 JSON 元数据解析。在 `ForEach(filtered)` 内部，每一行又通过 `t.id == filtered.first?.id` 再次调用 `filtered.first`，导致每一行都重新过滤并遍历整个列表。相同问题也存在于分组、后台会话数量等计算中，反复触发全量遍历。2000 条聊天时，单次重渲染约 3.7 秒。

```swift
// 问题代码
private var backgroundSessions: [ChatThread] {
    app.threads.filter { Self.tucked($0, favorited: app.isFavorited($0)) }
        .sorted { $0.updatedAt > $1.updatedAt }
}

private var rows: some View {
    ...
    } else {
        ForEach(filtered) { t in
            row(t, showProject: true, probe: t.id == filtered.first?.id)
        }
    }
    if app.threadsLoaded, !searching, !backgroundSessions.isEmpty {
        sessionsEntry
    }
}
```

**修复**：  
将 `shown`、`firstId`、`grouped`、`backgroundCount` 等参数在单次渲染中预先计算一次，ForEach 只消费结果，不再在第行内重新遍历。`backgroundSessions` 也去掉了不必要的排序，因为 `app.threads` 本身已按 `updatedAt` 排序。

```swift
// 修复代码
private var backgroundSessions: [ChatThread] {
    app.threads.filter { Self.tucked($0, favorited: app.isFavorited($0)) }
}

private var rows: some View {
    let shown = filtered
    let firstId = shown.first?.id
    let grouped = layout == .projects
        ? ThreadGrouping.groups(
            threads: shown,
            workspaces: app.workspaces,
            order: app.projectOrder,
            isFavorited: app.isFavorited
        )
        : []
    let backgroundCount = searching ? 0 : backgroundSessions.count
    ...
    } else {
        ForEach(shown) { t in
            row(t, showProject: true, probe: t.id == firstId)
        }
    }
    if app.threadsLoaded, backgroundCount > 0 {
        sessionsEntry(count: backgroundCount)
    }
}
```

---

### 问题 2：`isBackgroundRun` 每次访问都解析 `raw` JSON

**文件**: `ios-native/Alma/Chat/Models.swift`

**问题**：  
`isBackgroundRun` 是计算属性，每次访问都会重新解析 `raw["metadata"]?["personalRun"]`。`ThreadsView` 的 `filtered` 在遍历每条聊天时都会访问该属性，因此每一行渲染都反复触发 JSON 解析。这使问题 1 中的 O(n²) 路径每条分支都更加昂贵。

```swift
// 问题代码
var isBackgroundRun: Bool {
    !(raw["metadata"]?["personalRun"]?.isNull ?? true)
}
```

**修复**：  
将 `isBackgroundRun` 改为存储属性，在 `ChatThread.init?` 解码时读取一次。此后列表中任意数量的访问都不再重复解析 JSON。

```swift
// 修复代码
private(set) var isBackgroundRun: Bool

init?(_ json: JSONValue) {
    ...
    raw = json
    isBackgroundRun = !(json["metadata"]?["personalRun"]?.isNull ?? true)
}
```

---

### 问题 3：SwiftUI `repeatForever` 呼吸状态点以无限帧率重绘

**文件**: `ios-native/Alma/Personal/PersonalRunsView.swift`、`ios-native/Alma/Personal/PersonalSessionChip.swift`

**问题**：  
运行中状态点和会话状态点使用 SwiftUI 的 `withAnimation(.repeatForever(autoreverses: true))` 做透明度呼吸动画。该动画在视图存续期间会以 60–120fps 持续触发 SwiftUI 重渲染，即使只是 8pt/6pt 的状态点，也会持续占用主线程和渲染资源数小时。

```swift
// 问题代码：PersonalRunsView.StatusDot
Circle()
    .fill(Self.tint(status))
    .frame(width: 8, height: 8)
    .opacity(status == .running && breathe ? 0.35 : 1)
    .onAppear {
        guard status == .running, !still else { return }
        withAnimation(.easeInOut(duration: 0.9).repeatForever(autoreverses: true)) {
            breathe = true
        }
    }

// 问题代码：PersonalSessionDot
Circle()
    .fill(phase.color)
    .frame(width: 6, height: 6)
    .opacity(breathing && dim ? 0.3 : 1)
    .animation(
        breathing ? .easeInOut(duration: 0.9).repeatForever(autoreverses: true) : .default,
        value: dim
    )
    .onAppear { dim = breathing }
    .onChange(of: breathing) { _, on in dim = on }
```

**修复**：  
新增 `BreathingDot`，使用 `UIViewRepresentable` 包装 `UIView`，并在底层 `CABasicAnimation` 中执行透明度呼吸。Core Animation 在渲染服务器独立播放动画，不会唤醒 App 进行 SwiftUI 重绘。

```swift
// 修复后统一使用
BreathingDot(color: Self.tint(status), size: 8, breathing: status == .running && !still)
BreathingDot(color: phase.color, size: 6, breathing: phase == .running && !reduceMotion, low: 0.3)

// BreathingDot 核心
final class DotView: UIView {
    func sync() {
        layer.removeAnimation(forKey: Self.key)
        guard breathing, window != nil else { return }
        let a = CABasicAnimation(keyPath: "opacity")
        a.fromValue = 1
        a.toValue = low
        a.duration = 0.9
        a.autoreverses = true
        a.repeatCount = .infinity
        a.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        a.isRemovedOnCompletion = false
        layer.add(a, forKey: Self.key)
    }
}
```

---

### 问题 4：`TimelineView(.animation)` 未设置 `minimumInterval`，跟随显示器无限刷新

**文件**: `ios-native/Alma/Agents/AgentsHomeView.swift`、`ios-native/Alma/Design/ThinkingOrb.swift`、`ios-native/Alma/Chat/MessageRow.swift`

**问题**：  
`TimelineView(.animation)` 默认以设备最大帧率刷新，导致 herdr 工作指示器、ThinkingOrb 和 shimmer 等效果持续高频重绘。这些效果本身不需要 60–120fps，尤其当 agent 工作数小时时，会产生大量无意义的 CPU/GPU 负载。

```swift
// 问题代码：AgentsHomeView.AgentWorkingIndicator
TimelineView(.animation) { context in
    canvas(context.date...)
}

// 问题代码：ThinkingOrb
TimelineView(.animation(paused: reduceMotion)) { context in ... }

// 问题代码：MessageRow.Shimmer
TimelineView(.animation) { timeline in ... }
```

**修复**：  
为每个 `TimelineView` 设置明确的最低刷新间隔：herdr 工作指示器 15fps，ThinkingOrb 和 shimmer 30fps，在保证视觉效果的前提下大幅降低刷新频率。

```swift
// 修复代码
TimelineView(.animation(minimumInterval: 1.0 / 15)) { context in ... }
TimelineView(.animation(minimumInterval: 1.0 / 30, paused: reduceMotion)) { context in ... }
TimelineView(.animation(minimumInterval: 1.0 / 30)) { timeline in ... }
```

---

### 问题 5：父视图直接读取高频可变状态，导致整页或整行重复重建

**文件**: `ios-native/Alma/Personal/PersonalHomeView.swift`、`ios-native/Alma/Chat/MessageRow.swift`

**问题**：  
个人主页和消息行的 body 直接读取 `AppModel.agents`、运行状态等高频变化数据。当 Mac 端每约 2 秒推送新的后台运行快照时，整个个人主页（包括 Alma 脸部）或所有带会话 chip 的消息行都会重新渲染，包括 Markdown 渲染等昂贵内容。

```swift
// 问题代码：PersonalHomeView
private var tasks: [PersonalTask] { runs.tasks(live: app.agents) }
private var activeCount: Int { tasks.filter(\.isActive).count }

private var runsButton: some View {
    Button { ... } label: {
        PersonalRunsGlyph.image(tasks, scheme: colorScheme)
    }
    .accessibilityValue(activeCount == 0 ? Text("None") : Text("\(activeCount) in progress"))
}

// 问题代码：MessageRow.sessionChips
let shown = app.map { app in
    sessionRefs.filter { PersonalSessionChipState.of($0, in: app) != .resolving }
} ?? []
if !shown.isEmpty {
    VStack(alignment: .leading, spacing: 0) {
        ForEach(shown) { PersonalSessionChip(ref: $0) }
    }
    ...
}
```

**修复**：  
将状态读取下沉到小型子视图 `PersonalRunsButton`、`SearchButton` 和 `SessionChipList` 中。父视图只传入稳定参数，不再在 body 中直接订阅高频状态，这样后台快照更新只触发相关小视图重绘，而不是整页或所有消息行。

```swift
// 修复代码：PersonalHomeView
private var runsButton: some View {
    PersonalRunsButton(runs: runs, show: $showRuns)
}

private struct PersonalRunsButton: View {
    let runs: PersonalRunsModel
    @Binding var show: Bool
    @Environment(AppModel.self) private var app
    @Environment(\.colorScheme) private var colorScheme

    var body: some View {
        let tasks = runs.tasks(live: app.agents)
        let activeCount = tasks.filter(\.isActive).count
        Button { ... } label: {
            PersonalRunsGlyph.image(tasks, scheme: colorScheme)
        }
        ...
    }
}

// 修复代码：MessageRow
private var sessionChips: some View {
    let refs = sessionRefs
    if !refs.isEmpty { SessionChipList(refs: refs) }
}

private struct SessionChipList: View {
    let refs: [PersonalSessionRef]
    @Environment(AppModel.self) private var app: AppModel?
    ...
}
```

---

### 问题 6：`PersonalRunsGlyph` 每次渲染都重新绘制图像

**文件**: `ios-native/Alma/Personal/PersonalRunsView.swift`

**问题**：  
运行按钮图标每次渲染都会重新创建 `UIImage`、设置 SymbolConfiguration 并绘制，即使视觉结果只取决于“是否有等待中的任务”和“深色/浅色模式”。在后台状态频繁更新的场景中，这会反复浪费 CPU。

```swift
// 问题代码
static func image(_ tasks: [PersonalTask], scheme: ColorScheme) -> Image {
    let active = tasks.filter(\.isActive)
    guard !active.isEmpty else { return Image(systemName: symbol) }
    let traits = UITraitCollection(userInterfaceStyle: scheme == .dark ? .dark : .light)
    let waiting = active.contains { $0.status == .waiting }
    let dot = UIColor(waiting ? Theme.Personal.amber : Theme.Personal.teal)
        .resolvedColor(with: traits)
    let ink = UIColor.label.resolvedColor(with: traits)
    let cfg = UIImage.SymbolConfiguration(pointSize: pointSize, weight: .regular)
    ...
}
```

**修复**：  
仅保留会改变图像内容的两个状态作为缓存 key：`waiting` 和深色/浅色模式。命中缓存时直接返回已生成的 `Image`。

```swift
// 修复代码
let waiting = active.contains { $0.status == .waiting }
let key = "\(waiting)-\(scheme == .dark)"
if let hit = cache[key] { return hit }
let made = draw(waiting: waiting, scheme: scheme)
cache[key] = made
return made

@MainActor private static var cache: [String: Image] = [:]

@MainActor
private static func draw(waiting: Bool, scheme: ColorScheme) -> Image {
    let traits = UITraitCollection(userInterfaceStyle: scheme == .dark ? .dark : .light)
    ...
}
```

---

### 问题 7：`PersonalRunStore` 即使没有 UI 观察者也持续轮询

**文件**: `ios-native/Alma/Personal/PersonalSessionChip.swift`

**问题**：  
后台运行 store 在完成一次请求后，只要 `again` 为 true 就会在 500ms 后继续调度下一次请求，而没有检查当前是否仍有 chip 在屏幕上等待结果。当所有会话 chip 都消失后，轮询仍在后台继续，产生无意义的网络请求和唤醒。

```swift
// 问题代码
if again {
    again = false
    schedule(api, after: .milliseconds(500))
}
```

**修复**：  
只有仍有观察者（`watchers > 0`）时才继续调度。同时将 `again = false` 移到条件外，防止状态残留。

```swift
// 修复代码
if again, watchers > 0 {
    again = false
    schedule(api, after: .milliseconds(500))
}
again = false
```

---

### 问题 8：Alma 脸部空闲时仍以 60fps 持续重绘

**相关文件**: `ios-native/Alma/Agents/AgentsHomeView.swift`、`ios-native/Alma/Threads/ThreadsView.swift`、`ios-native/Mascot/index.html`

**问题**：  
根据提交说明，Alma 脸部（主页头部和列表中的 Alma 卡片）在静止空闲时仍永远以 60fps 重绘。每一帧包含 2D 重绘、GPU 回读、上传和 mipmap 重建，这是待机发热的主要来源之一。

**修复**：  
修复后 Alma 脸部动画在移动时以 30fps 绘制，仅呼吸时降低到 12fps；只有脸部内容真正变化才重新上传纹理，空闲时不再进行 GPU 回读。对应改动分布在原生视图和 `Mascot/index.html`。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8f54d2fb` | `fix(ios): the chat list no longer stalls on every tap with many background sessions`：将 `filtered.first`、分组、后台会话计数从 ForEach 内重复计算改为每次渲染计算一次；`isBackgroundRun` 从计算属性改为 init 时解析一次；新增 `ThreadListRenderTests`，2000 条聊天渲染耗时从 3.7s 降至 0.19s |
| `33d50980` | `fix(ios): stop the phone running hot while Alma sits idle`：限制 TimelineView 帧率，用 Core Animation 替换 SwiftUI repeatForever 状态点，隔离高频状态读取到子视图，缓存 runs 图标，修复无 watcher 时后台轮询，限制 Alma 脸部动画频率与回读 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **设备发热与耗电** | 高 | Alma 空闲时脸部 60fps 重绘、GPU 回读/上传；状态点与 shimmer 等动画无帧率限制，导致 CPU/GPU 长期高负载，手机发热、续航下降 |
| **聊天列表卡顿** | 高 | 大量后台会话时，点击列表、切换状态或重新渲染可能卡顿数秒；模拟器中 2000 条聊天单次重渲染约 3.7s |
| **交互不流畅** | 中 | herdr 工作指示器、ThinkingOrb、shimmer 等以 60–120fps 重绘，导致掉帧和滚动不流畅 |
| **后台资源浪费** | 中 | `PersonalRunStore` 在 UI 无观察者后仍持续轮询，产生多余的网络请求和电量消耗 |
| **用户困惑** | 低 | 列表卡顿可能导致点击响应延迟、界面假死，但不涉及数据错误 |

## 经验教训

### 1. 不要在 SwiftUI 渲染路径中做 O(n) 或昂贵的重复计算

SwiftUI 的 body 和列表行闭包可能被多次调用，任何在行内计算的 `filtered.first`、多次遍历数组或解析 JSON 都可能将渲染复杂度升级为 O(n²)。`filtered.first` 这种看似便宜的操作，在每次调用都重新计算 `filtered` 时代价极高。

**行动项**：在列表中禁止在行闭包内调用可能遍历整个数据源的 computed property；列表渲染前必须预计算 `firstId`、分组、计数等结果。建立 2000 条聊天的渲染性能基线并接入 CI。

### 2. 动画必须有明确的帧率预算

`TimelineView(.animation)` 和 SwiftUI 的 `repeatForever` 动画默认跟随设备最大刷新率，即使视图静止也可能持续触发主线程重绘。对于颜色/透明度呼吸、闪烁等简单效果，应优先使用 Core Animation，或将 `TimelineView` 限制到 15–30fps。

**行动项**：全面审查所有 `TimelineView(.animation)` 和 `withAnimation(.repeatForever)`，规定必须显式设置 `minimumInterval` 或迁移到 Core Animation。新增 `BreathingDotTests` 类测试，确保呼吸动画不再由 SwiftUI 驱动。

### 3. 高频变化的 Observable 状态应下沉到最小子视图

父视图直接读取 `AppModel.agents` 或后台运行快照，会让快照每次更新都重建整页或整行。将状态读取下沉到专用子视图可以使重建范围最小化，尤其是页面包含 Alma 脸部、Markdown 等昂贵内容时。

**行动项**：检查所有在父视图 body 中直接读取 `AppModel`、后台 run store 等高频状态的位置，将其抽成最小子视图。审查 `SessionChipList`、`PersonalRunsButton` 模式并推广。

### 4. 昂贵的绘制结果应缓存，后台轮询应受生命周期约束

每次渲染都重新绘制 `UIImage` 会累积大量无效 CPU 开销；而轮询 store 在没有观察者时继续调度则会造成网络和电量浪费。绘制缓存、watcher 计数和状态重置位置都需要明确管理。

**行动项**：为 iOS 原生项目中所有重复绘制或重复解析的资源建立缓存机制；为所有后台轮询 store 增加 watcher 计数或生命周期检查，`again` 等标志必须在所有路径下正确重置。

## 预防措施

### 短期

- [ ] 在 CI 中接入 `ThreadListRenderTests`，用 2000 条聊天验证列表重渲染耗时低于阈值
- [ ] 审查所有 `TimelineView(.animation)`，要求显式设置 `minimumInterval`
- [ ] 排查所有 `withAnimation(.repeatForever)`，将简单呼吸/闪烁动画迁移到 Core Animation
- [ ] 检查 `AppModel.agents` 和后台 run store 的读取位置，确保只在必要的小子视图中订阅
- [ ] 为 `PersonalRunStore` 增加 watcher 计数日志，避免无 UI 时继续轮询

### 长期

- [ ] 建立 SwiftUI 渲染性能测试基线与帧率监控指标，覆盖列表、主页、消息行等核心界面
- [ ] 建立统一的动画基础设施，区分 Core Animation、TimelineView 与 Metal 渲染的适用场景
- [ ] 将低频/高频状态通过更细粒度的 Observable 或 child view 传递，避免父视图重建
- [ ] 增加后台会话、运行状态等高频数据源的采样和推送频率控制，减少客户端无效重绘
- [ ] 在程序化绘制资源（如 `PersonalRunsGlyph`）中推广惰性缓存，防止重复绘制

## 相关文档

- `ios-native/Alma/Chat/Models.swift` - `ChatThread.isBackgroundRun` 由计算属性改为解码时读取一次
- `ios-native/Alma/Threads/ThreadsView.swift` - 聊天列表 O(n²) 渲染修复，预计算列表首项、分组和后台会话计数
- `ios-native/AlmaTests/ThreadListRenderTests.swift` - 新增 2000 条聊天列表渲染性能测试
- `ios-native/Alma/App/AppModel.swift` - 新增 DEBUG 测试用 `seedThreadsForTesting`
- `ios-native/Alma/Agents/AgentsHomeView.swift` - herdr 工作指示器限制为 15fps
- `ios-native/Alma/Chat/MessageRow.swift` - `SessionChipList` 子视图隔离状态，shimmer 限制为 30fps
- `ios-native/Alma/Design/BreathingDot.swift` - 新增 Core Animation 驱动的呼吸状态点
- `ios-native/Alma/Design/ThinkingOrb.swift` - ThinkingOrb 限制为 30fps
- `ios-native/Alma/Personal/PersonalHomeView.swift` - 分离 `PersonalRunsButton`、`SearchButton`，避免整页重建
- `ios-native/Alma/Personal/PersonalRunsView.swift` - `PersonalRunsGlyph` 缓存，状态点迁移到 BreathingDot
- `ios-native/Alma/Personal/PersonalSessionChip.swift` - 会话状态点迁移到 BreathingDot，修复 run store 无观察者轮询
- `ios-native/AlmaTests/BreathingDotTests.swift` - 呼吸点 Core Animation 行为测试
- `ios-native/Mascot/index.html` - Alma 脸部网页版动画频率与纹理上传策略调整