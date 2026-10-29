# Postmortem: iPad侧边栏布局问题修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-294 |
| **严重级别** | P2 - 一般（用户体验与布局缺陷） |
| **影响范围** | 所有在 iPad 分屏/侧边栏中使用聊天列表和 Agents 工作区的用户，尤其是 340pt 窄侧边栏场景 |
| **发生时间** | 2026-10-30 01:24:32 ~ 2026-10-30 01:27:41 +0800 |
| **持续时间** | 约 3 分 9 秒（两个修复提交之间的时间窗口） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故是 iPad 侧边栏在特定布局与交互下出现的两类体验问题。

第一类问题出现在**聊天列表**。在 iPad 分屏视图中，每次选择聊天会话时，系统会向 `NavigationSplitView` 写回一个不同的列可见性枚举值。原始绑定没有对语义等价值做归一化，导致 iPadOS 27 把这些等价变化播放成“侧边栏收缩后再展开”的动画。用户每次点击聊天列表，侧边栏都会闪烁一次，表现为明显的视觉不稳定。

第二类问题出现在 **Agents 工作区侧边栏**。在 340pt 的窄侧边栏中，导航栏原本需要同时容纳返回按钮、空间标题（含展开箭头和路由状态图标）、More、New 和侧边栏开关等多类元素。标题与多个按钮相互挤压、紧贴，影响可读性和可点击性。最终修复将标题从导航栏迁移到列表内容区作为标题头，导航栏只保留操作按钮。

该事故不涉及数据安全、数据丢失或服务不可用，属于 P2 级别的 iPad 端布局与交互动效缺陷。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-30 01:24:32 | 修复 iPad 侧边栏在每次选择聊天时收缩再展开的问题 | `82be0d94` |
| 2026-10-30 01:27:41 | 修复 iPad Agents 侧边栏标题与按钮拥挤的问题，将标题迁移到列表头部 | `19a57a57` |

## 根因分析

### 问题 1: NavigationSplitView 列可见性绑定直接透传等价状态

**文件**: `ios-native/Alma/Threads/ThreadsView.swift`

**问题**：

在 iPad 分屏模式下，`NavigationSplitView` 用 `.doubleColumn` 和 `.all` 表示双列布局时，二者含义相同，但枚举值不同。用户选择聊天行时，系统会向 `columnVisibility` 写入新的可见性值。原始实现把 `$columns` 直接交给 `NavigationSplitView`，任何枚举级别的变化都会被原样写入状态。iPadOS 27 将 `.doubleColumn` 与 `.all` 之间的切换视为一次真实的列显示变化，从而播放“侧边栏收缩再展开”的动画。

同时，选择会话的 `selection` 和 `agentSelection` 绑定也在默认系统事务中修改 `path`，进一步被列动画机制放大。

```swift
// 问题代码
private var selection: Binding<String?> {
    Binding(get: { path.first }, set: { id in path = id.map { [$0] } ?? [] })
}

private var agentSelection: Binding<String?> {
    Binding(get: { path.count > 1 ? path[1] : nil }, set: { id in path = [AgentRoute.home] + (id.map { [$0] } ?? []) })
}

// 这里直接透传原始 $columns
NavigationSplitView(columnVisibility: $columns) {
    ...
}
```

**修复**：

引入 `columnsShown` 自定义 Binding，只根据“是否显示侧边栏”这一业务语义判断是否更新状态。仅当真实显示/隐藏状态发生变化时，才把状态写为 `.all` 或 `.detailOnly`，避免等价列状态反复写入。

同时新增 `steady(_:)` 方法，通过 `withTransaction` 禁用动画，让选择会话时页面内容直接替换，避免系统把列状态变化解释为需要动画的转换。

```swift
// 修复代码
private var selection: Binding<String?> {
    Binding(get: { path.first }, set: { id in steady { path = id.map { [$0] } ?? [] } })
}

private var columnsShown: Binding<NavigationSplitViewVisibility> {
    Binding(get: { columns }, set: { v in
        let shown = v != .detailOnly
        if shown != (columns != .detailOnly) { columns = shown ? .all : .detailOnly }
    })
}

private func steady(_ change: () -> Void) {
    var t = Transaction()
    t.disablesAnimations = true
    withTransaction(t, change)
}

private var agentSelection: Binding<String?> {
    Binding(get: { path.count > 1 ? path[1] : nil }, set: { id in steady { path = [AgentRoute.home] + (id.map { [$0] } ?? []) } })
}

// 使用归一化后的绑定
NavigationSplitView(columnVisibility: columnsShown) {
    ...
}
```

---

### 问题 2: iPad Agents 窄侧边栏导航栏内容超载

**文件**: `ios-native/Alma/Agents/AgentsHomeView.swift`, `ios-native/Alma/App/RouteTitle.swift`

**问题**：

Agents 工作区的导航栏标题由 `routeTitle` 修饰符统一渲染在 `ToolbarItem(placement: .principal)` 中。这个位置在普通宽度下合理，但在 iPad 340pt 的窄侧边栏中，导航栏还需要容纳返回按钮、More、New、侧边栏开关等操作控件。标题及其 chevron、路由图标与这些按钮一同挤在导航栏里，导致控件紧贴、重叠，空间名称难以阅读，空间切换菜单也难以稳定触发。

更底层的问题是 `RouteTitle` 的标题样式被封装为私有 `label(chevron:)` 方法，只能在导航栏中使用，无法在内容区调用或放大显示，因此页面无法自行降级布局。

```swift
// AgentsHomeView.swift 问题代码
.routeTitle(current(snapshot)?.label ?? "Agents", menuShown: workspaceID == nil && snapshot.workspaces.count > 1) {
    spaceMenu(snapshot)
}

// RouteTitle.swift 问题代码
ToolbarItem(placement: .principal) {
    if menuShown {
        Menu { menu() } label: { label(chevron: true) }
            .buttonStyle(.plain)
    } else {
        label(chevron: false)
    }
}

private func label(chevron: Bool) -> some View {
    HStack(spacing: 5) {
        Text(title).font(.headline).lineLimit(1)
        ...
    }
}
```

**修复**：

为 `routeTitle` 增加 `inHeading` 参数。当侧边栏选中状态存在时，标题不再占据导航栏 principal 位置，而是由内容区中的一个新 `RouteHeading` 视图负责渲染。`inHeading` 为 true 时，导航栏 principal 只放一个透明占位，避免系统重新绘制标题。

同时将标题样式抽取为可复用的 `RouteTitleLabel`，支持普通导航栏尺寸和内容区大标题两种模式。这样既保留标题用于切换空间菜单的能力，又释放了窄导航栏的操作按钮空间。

```swift
// 修复代码：AgentsHomeView.swift
.routeTitle(
    current(snapshot)?.label ?? "Agents",
    menuShown: workspaceID == nil && snapshot.workspaces.count > 1,
    inHeading: sidebarSelection != nil
) {
    spaceMenu(snapshot)
}

// Section header 中新增：
if (workspaceID == nil && snapshot.workspaces.count > 1) || !urgent.isEmpty || sidebarSelection != nil {
    VStack(alignment: .leading, spacing: 14) {
        if sidebarSelection != nil {
            RouteHeading(
                title: current(snapshot)?.label ?? "Agents",
                menuShown: workspaceID == nil && snapshot.workspaces.count > 1
            ) {
                spaceMenu(snapshot)
            }
            .padding(.horizontal, Theme.Spacing.gutter)
        }
        ...
    }
}
```

```swift
// 修复代码：RouteTitle.swift
struct RouteTitle<MenuContent: View>: ViewModifier {
    let title: String
    let menuShown: Bool
    @ViewBuilder let menu: () -> MenuContent

    /// 标题是否放在内容区标题头，而不是导航栏。
    var inHeading = false

    func body(content: Content) -> some View {
        content
            .navigationTitle(title)
            .toolbar {
                ToolbarItem(placement: .principal) {
                    if inHeading {
                        // 保持占位，避免导航栏绘制标题。
                        Color.clear.frame(width: 1, height: 1).accessibilityHidden(true)
                    } else if menuShown {
                        Menu { menu() } label: { RouteTitleLabel(title: title, chevron: true, route: route) }
                            .buttonStyle(.plain)
                    } else {
                        RouteTitleLabel(title: title, chevron: false, route: route)
                    }
                }
            }
    }

    private var route: TunnelRoute? { app.shownRoute }
}

struct RouteHeading<MenuContent: View>: View {
    @Environment(AppModel.self) private var app
    let title: String
    let menuShown: Bool
    @ViewBuilder let menu: () -> MenuContent

    var body: some View {
        Group {
            if menuShown {
                Menu { menu() } label: { RouteTitleLabel(title: title, chevron: true, route: app.shownRoute, large: true) }
                    .buttonStyle(.plain)
            } else {
                RouteTitleLabel(title: title, chevron: false, route: app.shownRoute, large: true)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityAddTraits(.isHeader)
    }
}
```

---

### 问题 3: 路由状态访问逻辑分散，导致 heading 与 bar 样式来源不一致

**文件**: `ios-native/Alma/App/RouteTitle.swift`

**问题**：

原 `RouteTitle` 中直接内联了 `route` 的计算逻辑。新增 `RouteHeading` 后，如果继续内联，会导致路由状态获取逻辑在两个视图中重复，并且普通标签和大标签样式容易不一致。

```swift
// 问题代码
private var route: TunnelRoute? {
    #if DEBUG
    if let dev = ProcessInfo.processInfo.environment["ALMA_DEV_ROUTE"] { return TunnelRoute(rawValue: dev) }
    #endif
    return app.status.isOnline ? app.route : nil
}
```

**修复**：

将 `route` 上移到 `AppModel` 的 `shownRoute` 扩展中，`RouteTitle` 与 `RouteHeading` 都通过 `app.shownRoute` 获取。这样可以保证不同上下文中的路由指示来源一致，并减少重复逻辑。

```swift
// 修复代码
extension AppModel {
    /// The road to the Mac while there is one.
    var shownRoute: TunnelRoute? {
        #if DEBUG
        if let dev = ProcessInfo.processInfo.environment["ALMA_DEV_ROUTE"] { return TunnelRoute(rawValue: dev) }
        #endif
        return status.isOnline ? route : nil
    }
}
```

## 复现步骤

1. 在 iPad 上打开应用，使用分屏或侧边栏布局。
2. 进入聊天列表，在不同聊天之间点击选择。
3. 观察侧边栏在每次选择时是否收缩后再展开。
4. 进入 Agents 工作区，在 340pt 窄侧边栏中观察导航栏。
5. 观察标题、返回按钮、More、New、侧边栏开关是否相互挤压或重叠。

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 聊天列表侧边栏选择时收缩再展开 | 初始实现直接透传 `NavigationSplitViewVisibility`，未归一化等价状态，也未禁用选择路径动画 |
| Agents 侧边栏标题与按钮拥挤 | 初始实现将标题固定放在 navigation bar principal，未针对窄侧边栏提供标题降级方案 |
| 路由状态访问逻辑分散 | `route` 计算逻辑内联在单一 modifier 中，新增视图后容易产生不一致 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `82be0d94` | fix(ios): iPad sidebar no longer shrinks and grows on every chat pick |
| `19a57a57` | fix(ios): iPad agents sidebar — the title heads the list, the bar keeps its buttons |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉/动画问题** | 中 | 每次选择聊天会话，侧边栏收缩后再展开，造成视觉闪烁和不稳定感 |
| **可用性下降** | 中 | Agents 侧边栏导航栏标题、返回按钮、More、New、侧边栏开关相互拥挤，影响点击和阅读 |
| **操作精度下降** | 低 | 在窄栏中用户可能误触相邻操作按钮 |
| **一致性变化** | 低 | Agents 标题从导航栏迁移到列表内容区，用户需要适应新位置 |

## 经验教训

### 1. 不直接透传系统写回的 UI 状态，业务上等价的枚举值需要归一化

`NavigationSplitViewVisibility` 的 `.doubleColumn` 和 `.all` 在双列布局下业务语义相同，但系统可能写入不同枚举值。若直接透传，会触发无意义的动画。需要为 Binding setter 增加语义归一化层，并在写入前比较语义状态是否真正发生变化。

**行动项**: 审查所有 `NavigationSplitView` 列可见性绑定，统一使用布尔语义判断是否显示侧边栏；对路径修改使用禁用动画的事务。

---

### 2. 窄侧边栏的布局必须优先保证操作控件可用，标题可降级到内容头部

340pt 的侧边栏非常窄，导航栏空间有限。标题、chevron、路由图标等辅助信息不应与返回、More、New 等操作按钮争抢空间。应把标题降级到列表内容区，导航栏只保留操作按钮。

**行动项**: 为窄侧边栏建立布局规范，明确导航栏只容纳必要操作；标题、筛选器、辅助状态在内容头部展示。

---

### 3. UI 组件应支持上下文变体，避免样式和逻辑重复

原 `RouteTitle` 只能把标题渲染在导航栏，无法在内容区复用。修复中抽取出 `RouteTitleLabel` 和 `RouteHeading`，分别服务于 bar 与 heading 场景。这样既解决了布局问题，也减少了后续维护成本。

**行动项**: 对可能在不同容器中使用的 UI 片段，提前抽取出可配置的组件变体，并补充 SwiftUI Previews 覆盖窄栏和常规宽度。

---

### 4. 动画和状态变更必须显式控制

系统会默认对状态变化施加动画。对于数据路径切换这类不应当被解释为布局变化的操作，应使用 `withTransaction` 显式禁用动画，而不是依赖系统默认行为。

**行动项**: 统一封装类似 `steady(_:)` 的动画禁用事务，并用于所有路径修改、选择切换等场景；新增 lint 或代码评审规则，避免在涉及列布局的状态变更中直接写入 `path`/`columns`。

## 预防措施

### 短期

- [ ] 检查所有 `NavigationSplitView(columnVisibility:)` 绑定，确保没有直接透传语义等价值。
- [ ] 为 iPad 分屏侧边栏增加截图测试或 UI 测试，覆盖聊天选择和 Agents 工作区标题布局。
- [ ] 在 iPadOS 27 模拟器上回归选择会话、切换空间、展开空间菜单等场景。

### 长期

- [ ] 建立窄栏布局规范：导航栏只保留操作控件，标题和辅助状态降级到内容区。
- [ ] 封装列可见性状态机，统一处理 `.all`、`.doubleColumn` 等语义等价状态。
- [ ] 将动画禁用事务收敛为统一工具函数，并推广到所有路径修改类操作。
- [ ] 为 `RouteTitle`/`RouteHeading`/`RouteTitleLabel` 补充 Previews，覆盖 bar 与 heading、窄栏与常规宽度。

## 相关文档

- `ios-native/Alma/Threads/ThreadsView.swift` - iPad 聊天列表的 NavigationSplitView 列可见性绑定与选择路径处理。
- `ios-native/Alma/Agents/AgentsHomeView.swift` - Agents 工作区侧边栏标题、WorkspaceBar 与紧迫项列表布局。
- `ios-native/Alma/App/RouteTitle.swift` - RouteTitle、RouteHeading、RouteTitleLabel 与 `AppModel.shownRoute` 扩展。