# Postmortem: iOS界面视觉回归修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-290 |
| **严重级别** | P2 - 中等（用户可见的视觉与体验回归，不涉及数据安全或稳定性） |
| **影响范围** | iOS 原生版 Alma 1.65 中所有使用项目列表（Threads）和 Agents 首页的用户；特别影响多项目、多工作区以及存在 Needs-you 事项的用户 |
| **发生时间** | 2026-10-29 01:09 ~ 2026-10-29 01:13（修复提交时间；回归自 1.65 版本引入） |
| **持续时间** | 约 4 分钟（两次修复提交间隔） |
| **修复 Commits** | 2 个 |

## 事故描述

iOS 1.65 版本的一次视觉改版引入了两类用户体验回归。

在项目列表页（`ThreadsView`）中，项目分组标题使用了 13pt 的 `footnote` 字重，且被 SwiftUI `List` 的 `plain` 样式强制扩展到 44pt 行高并垂直居中。结果是：折叠后的项目标题总高度约 54pt；标题上方的空白取决于该标题前是否有聊天记录，导致分组间距不均匀，用户难以快速区分项目边界。标题本身字号过小，可读性不足。

在 Agents 首页（`AgentsHomeView`）中，1.65 版本将工作区切换入口藏入标题菜单，使多工作区用户难以发现；Needs-you 区域被改为纵向行，并且只展示前 3 个已完成 agent；同时每个 agent 图标按状态着色，视觉噪音较大。该回归被修复为恢复横向工作区栏和横向 Needs-you 卡片，并将状态图标改回安静的单一色块。

两个修复提交均发生在 2026-10-29 凌晨，版本号由 1.65 升至 1.66。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-29 01:09:39 | 修复 Agents 首页：恢复工作区栏与 Needs-you 横向卡片，简化 agent 图标 | `aa60ce6e` |
| 2026-10-29 01:13:14 | 修复项目列表：标题可读性、行高与分组间距；版本号升至 1.66 | `190bbe2f` |

## 根因分析

本次回归的根因可以归结为：1.65 版本在改变视觉层级和交互入口时，没有正确处理 SwiftUI 列表布局的默认行为，也没有为受影响页面建立视觉回归防线。具体问题如下：

### 问题 1：项目分组标题在 `plain` 列表中被强制 44pt 行高，导致间距不均且可读性差

**文件**: `ios-native/Alma/Threads/ThreadsView.swift`

**问题**：

`GroupHeader` 使用 `.footnote.weight(.semibold)` 作为标题字号。SwiftUI `List` 的 `plain` 样式默认将每一行的最小高度设为 44pt 并居中内容。标题行因此产生了不可控的上下留白；同时旧的 `first` 布尔值只区分“第一个标题”和“后续标题”，无法表达“折叠项目后一个紧随其后的标题”所需的紧凑间距。

```swift
// 问题代码
struct GroupHeader: View {
    let title: String
    let count: Int?
    let collapsed: Bool?
    var first = false
    var muted = false

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(title)
                .font(.footnote.weight(.semibold))        // 标题过小
                .foregroundStyle(muted ? Theme.Text.secondary : Theme.Text.primary)
                .lineLimit(1)
            Spacer(minLength: 12)
            if let count {
                Text("\(count)")
                    .font(.footnote.monospacedDigit())     // 数量字号过小
                    .foregroundStyle(Theme.Text.secondary)
            }
            if let collapsed {
                Image(systemName: "chevron.down")
                    .font(.caption2.weight(.semibold))     // 折叠指示符过小
                    .foregroundStyle(Theme.Text.tertiary)
                    .rotationEffect(.degrees(collapsed ? -90 : 0))
                    .frame(width: 14)
            }
        }
        .padding(.top, first ? 8 : 24)                     // 只能处理两种简单情况
        .contentShape(Rectangle())
        .textCase(nil)
    }
}
```

同时列表没有显式关闭默认最小行高：

```swift
// 问题代码
.listStyle(.plain)
.listSectionSpacing(0)
.scrollContentBackground(.hidden)
```

这导致 SwiftUI 将标题行也当作普通 cell 处理，强制 44pt 行高并居中，使标题上下的视觉空间不在设计控制范围内。

**修复**：

引入四个明确的间距常量，并使用 `gap` 参数替代 `first` 布尔值。标题字号提升为 `title3.semibold`，数量使用 `subheadline`，折叠指示符使用 `footnote`。列表显式设置 `.environment(\.defaultMinListRowHeight, 0)`，让行高由内容决定。

```swift
// 修复代码
struct GroupHeader: View {
    let title: String
    let count: Int?
    let collapsed: Bool?
    var gap: CGFloat = GroupHeader.groupGap
    var muted = false

    static let firstGap: CGFloat = 8
    static let groupGap: CGFloat = 22
    static let stackedGap: CGFloat = 16
    static let titleGap: CGFloat = 2

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(title)
                .font(.title3.weight(.semibold))           // 标题可读
                .foregroundStyle(muted ? Theme.Text.secondary : Theme.Text.primary)
                .lineLimit(1)
            Spacer(minLength: 12)
            if let count {
                Text("\(count)")
                    .font(.subheadline.monospacedDigit())
                    .foregroundStyle(Theme.Text.secondary)
            }
            if let collapsed {
                Image(systemName: "chevron.down")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Theme.Text.tertiary)
                    .rotationEffect(.degrees(collapsed ? -90 : 0))
                    .frame(width: 14)
            }
        }
        .padding(.top, gap)
        .padding(.bottom, GroupHeader.titleGap)
        .contentShape(Rectangle())
        .textCase(nil)
    }
}
```

```swift
// 修复代码
.listStyle(.plain)
.listSectionSpacing(0)
// A plain list pads every row up to 44pt and centres it, which
// gave each title line a different gap above and below; the
// rows here size themselves.
.environment(\.defaultMinListRowHeight, 0)
.scrollContentBackground(.hidden)
```

### 问题 2：分组标题的 `first` 布尔值无法表达“折叠后紧跟标题”的间距状态

**文件**: `ios-native/Alma/Threads/ThreadsView.swift`

**问题**：

旧逻辑只判断“当前标题是否为页面第一个标题”。如果前一个项目处于折叠状态，那么当前标题前面没有展开的聊天列表，但仍会被加上 `24pt` 的 `groupGap`，导致视觉上空出一大块。反过来，如果前面有聊天，间距又依赖未知的默认行高。

```swift
// 问题代码
ForEach(groups) { g in
    let isCollapsed = collapsed.contains(g.id) && !searching
    Button { setCollapsed(g.id, !isCollapsed) } label: {
        GroupHeader(
            title: g.title,
            count: g.threads.count,
            collapsed: isCollapsed,
            first: pinned.isEmpty && g.id == groups.first?.id,
            muted: !g.isProject
        )
    }
    ...
}
```

**修复**：

引入 `isFolded(_:)` 辅助方法，并通过 `enumerated()` 获取当前和前一个分组，根据前一个分组是否折叠决定间距：

```swift
// 修复代码
private func isFolded(_ g: ThreadGrouping.Group) -> Bool {
    collapsed.contains(g.id) && !searching
}

let all = groups
ForEach(Array(all.enumerated()), id: \.element.id) { i, g in
    let isCollapsed = isFolded(g)
    // A title right under another collapsed title has no
    // chats to close off, so it follows at the tight gap.
    let gap = i == 0
        ? (pinned.isEmpty ? GroupHeader.firstGap : GroupHeader.groupGap)
        : (isFolded(all[i - 1]) ? GroupHeader.stackedGap : GroupHeader.groupGap)

    Button { setCollapsed(g.id, !isCollapsed) } label: {
        GroupHeader(
            title: g.title,
            count: g.threads.count,
            collapsed: isCollapsed,
            gap: gap,
            muted: !g.isProject
        )
    }
    ...
}
```

### 问题 3：Agents 首页工作区切换器被移入标题菜单，可发现性下降

**文件**: `ios-native/Alma/Agents/AgentsHomeView.swift`

**问题**：

1.65 版本将工作区切换器从页面内联区域移入导航栏标题菜单。工作区是用户高频切换的入口，将其藏在标题菜单中降低了可发现性，也增加了操作步骤。

```swift
// 问题代码
.navigationTitle(current(snapshot)?.label ?? "Agents")
.navigationBarTitleDisplayMode(.large)
.toolbarTitleMenu { workspacePicker(snapshot) }

@ViewBuilder
private func workspacePicker(_ snapshot: HerdrSnapshot) -> some View {
    if snapshot.workspaces.count > 1 {
        Picker("Workspace", selection: $selected.animation(Motion.snappy)) {
            Label("All Workspaces", systemImage: "square.stack.3d.up").tag("")
            ForEach(snapshot.workspaces) { ws in
                let blocked = snapshot.panes.contains {
                    $0.workspaceID == ws.id && $0.agentStatus == .blocked
                }
                Label(ws.label, systemImage: blocked ? "exclamationmark.circle.fill" : "folder").tag(ws.id)
            }
        }
    }
}
```

**修复**：

删除标题菜单中的 `workspacePicker`，改为大标题 `inline` 模式，并在列表顶部恢复内联的横向 `WorkspaceBar`：

```swift
// 修复代码
.navigationTitle(current(snapshot)?.label ?? "Agents")
.navigationBarTitleDisplayMode(.inline)

// rows() 内部
if snapshot.workspaces.count > 1 {
    WorkspaceBar(snapshot: snapshot, selected: $selected)
        .listRowInsets(EdgeInsets())
        .listRowBackground(Color.clear)
}

private struct WorkspaceBar: View {
    let snapshot: HerdrSnapshot
    @Binding var selected: String

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    chip("All", id: "", waiting: false)
                    ForEach(snapshot.workspaces) { ws in
                        chip(
                            ws.label,
                            id: ws.id,
                            waiting: snapshot.panes.contains {
                                $0.workspaceID == ws.id && $0.agentStatus == .blocked
                            }
                        )
                    }
                }
                .padding(.horizontal, Theme.Spacing.gutter)
                .padding(.vertical, 2)
            }
            .onAppear { proxy.scrollTo(selected, anchor: .center) }
        }
    }
    ...
}
```

### 问题 4：Needs-you 由横向卡片改为纵向行，并限制只显示前 3 个已完成 agent

**文件**: `ios-native/Alma/Agents/AgentsHomeView.swift`

**问题**：

1.65 版本使用 `prefix(3)` 截断已完成 agent，导致其他需要用户关注但尚未处理完成的 agent 被隐藏。同时将原本适合横向扫读的卡片改为纵向 `NeedsYouRow`。

```swift
// 问题代码
let urgent = mine.filter { $0.agentStatus == .blocked }
    + mine.filter { $0.agentStatus == .done }.prefix(3)

if !urgent.isEmpty {
    Section("Needs You") {
        ForEach(urgent) { pane in
            NavigationLink(value: AgentRoute.pane(pane.id)) {
                NeedsYouRow(snapshot: snapshot, pane: pane)
            }
        }
    }
}
```

**修复**：

移除 `prefix(3)`，恢复横向 `ScrollView` 与 `NeedsYouCard`。卡片固定为 180×104pt，能同时展示状态、标题和工作区名称，适合横向扫读。

```swift
// 修复代码
let urgent = mine.filter { $0.agentStatus == .blocked }
    + mine.filter { $0.agentStatus == .done }

if !urgent.isEmpty {
    Section("Needs You") {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 10) {
                ForEach(urgent) { pane in
                    NavigationLink(value: AgentRoute.pane(pane.id)) {
                        NeedsYouCard(snapshot: snapshot, pane: pane)
                    }
                    .buttonStyle(.pressable)
                }
            }
            .padding(.horizontal, Theme.Spacing.gutter)
            .padding(.vertical, 4)
        }
        .listRowInsets(EdgeInsets())
        .listRowBackground(Color.clear)
    }
}
```

新增的卡片组件：

```swift
private struct NeedsYouCard: View {
    let snapshot: HerdrSnapshot
    let pane: HerdrPane

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                AgentStatusDot(status: pane.agentStatus)
                Text(pane.agentStatus == .blocked ? "Needs input" : pane.agentStatus.label)
            }
            .font(.caption)
            .foregroundStyle(Theme.Text.secondary)

            Text(snapshot.name(of: pane))
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Theme.Text.primary)
                .lineLimit(2)
                .multilineTextAlignment(.leading)

            Spacer(minLength: 0)

            Text(snapshot.workspace(pane.workspaceID)?.label ?? "")
                .font(.caption2)
                .foregroundStyle(Theme.Text.secondary)
                .lineLimit(1)
        }
        .padding(12)
        .frame(width: 180, height: 104, alignment: .topLeading)
        .background(Theme.Surface.composer, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
    }
}
```

### 问题 5：Agent 图标按状态着色，造成视觉噪音

**文件**: `ios-native/Alma/Agents/AgentsHomeView.swift`

**问题**：

旧版 `AgentIcon` 使用 `status.tileColor.gradient` 为每个状态着色，例如 `blocked` 为橙色、`working` 为蓝色、`done` 为绿色。这种设计使图标在列表中过于抢眼，干扰用户对文本信息的扫读。其状态语义应当由行尾的 `StatusAccessory` 承担。

```swift
// 问题代码
struct AgentIcon: View {
    let isAgent: Bool
    let status: AgentStatus

    var body: some View {
        RoundedRectangle(cornerRadius: 8, style: .continuous)
            .fill(status.tileColor.gradient)
            .frame(width: 30, height: 30)
            .overlay {
                Image(systemName: isAgent ? status.glyph : "terminal.fill")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(.white)
                    .symbolEffect(.pulse, isActive: status == .working)
                    .contentTransition(.symbolEffect(.replace))
            }
            .animation(Motion.snappy, value: status)
    }
}
```

同时为状态色和图标名定义了专用扩展：

```swift
// 问题代码
extension AgentStatus {
    var tileColor: Color {
        switch self {
        case .blocked: .orange
        case .working: .blue
        case .done: .green
        case .idle, .unknown: .gray
        }
    }

    var glyph: String {
        switch self {
        case .blocked: "hand.raised.fill"
        case .working: "sparkle"
        case .done: "checkmark"
        case .idle, .unknown: "sparkle"
        }
    }
}
```

**修复**：

图标改为安静的单一 `Surface.composer` 底色和 `Theme.Text.secondary` 图标色，仅保留“agent”与“shell”的区分。状态的语义放在行尾的 `StatusAccessory` 中。

```swift
// 修复代码
struct AgentIcon: View {
    let isAgent: Bool
    let status: AgentStatus

    var body: some View {
        RoundedRectangle(cornerRadius: 9, style: .continuous)
            .fill(Theme.Surface.composer)
            .frame(width: 36, height: 36)
            .overlay {
                Image(systemName: isAgent ? "sparkle" : "terminal")
                    .font(.system(size: 15, weight: .medium))
                    .foregroundStyle(Theme.Text.secondary)
                    .symbolEffect(.pulse, isActive: status == .working)
            }
    }
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `aa60ce6e` | fix(ios): agents home goes back to the workspace bar and Needs-you cards, with plain icons |
| `190bbe2f` | fix(ios): Projects list titles are readable and the gaps between projects are even; iOS 1.66 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **可读性下降** | 中等 | 项目标题使用 13pt footnote，字号过小，难以扫读；`plain` 列表强制 44pt 行高并居中，导致标题上下空白不可控 |
| **分组间距不一致** | 中等 | 折叠项目后的标题与有聊天记录前的标题之间间距相同，导致视觉节奏混乱，难以判断分组边界 |
| **工作区切换入口难发现** | 高 | 高频使用的工作区切换器被隐藏在标题菜单中，降低可发现性，增加多工作区用户的操作成本 |
| **Needs-you 信息被截断** | 中等 | 已完成 agent 只显示前 3 个，其他需要用户关注的 agent 被隐藏 |
| **视觉噪音** | 低 | 状态色图标过于抢眼，干扰用户对文本信息的读取；状态语义与图标语义重复表达 |

## 经验教训

### 1. 高频导航入口不应隐藏在标题菜单中

工作区切换是 Agents 首页的高频操作。1.65 版本将其移入标题菜单后，用户在标题区域很难发现该入口，还增加了一步操作。高频上下文切换器应作为页面内联元素展示。

**行动项**: 对所有 iOS 页面进行一次导航可发现性评审；高频入口必须使用显式的内联控件，标题菜单仅承载低频、次要操作。

### 2. SwiftUI `List` 自定义行必须显式控制行高与间距

`List` 的 `plain` 样式默认会给每行设置 44pt 最小行高并居中内容。对于自定义的 section header 或卡片行，如果不设置 `.environment(\.defaultMinListRowHeight, 0)`，就会产生不可控的空白。间距应当由设计常量显式控制，而不是依赖默认 cell 行为。

**行动项**: 建立 SwiftUI `List` 布局检查清单。所有自定义行都必须审核 `defaultMinListRowHeight`、`listRowInsets` 和 `listRowBackground` 配置；间距使用设计系统常量。

### 3. 视觉改版必须配套回归测试与截图审核

1.65 版本一次引入了多页面视觉改动，但没有足够的截图或 snapshot 测试来捕获回归。标题字号变小、工作区入口被藏、Needs-you 被截断这些问题本应在合并前通过视觉 diff 发现。

**行动项**: 为 `ThreadsView` 和 `AgentsHomeView` 增加 snapshot 测试，覆盖多项目、折叠/展开、多工作区、blocked/done Needs-you 等状态。视觉改版 PR 必须附上 before/after 截图。

## 预防措施

### 短期

- [ ] 为 `ThreadsView` 与 `AgentsHomeView` 添加 iOS snapshot / perceptual diff 测试，覆盖重点状态组合
- [ ] 人工 QA 对 1.66 的项目列表和 Agents 首页进行视觉走查
- [ ] 将 `GroupHeader` 的 `firstGap/groupGap/stackedGap/titleGap` 与 `WorkspaceBar`/`NeedsYouCard` 纳入设计系统文档
- [ ] 在代码评审 checklist 中加入 SwiftUI `List` 自定义行的行高与间距检查项

### 长期

- [ ] 建立 iOS CI 视觉回归管线，对关键页面进行截图 diff，阻止未预期视觉变更合并
- [ ] 提取复用组件，避免后续页面级样式漂移；例如 `GroupHeader`、`WorkspaceBar`、`NeedsYouCard`、`AgentIcon`
- [ ] 对导航架构进行统一评审，明确高频切换器的展示层级
- [ ] 记录并培训 SwiftUI `plain` 列表默认行高、内容垂直居中带来的布局陷阱

## 相关文档

- `ios-native/Alma/Threads/ThreadsView.swift` - 项目列表 `ThreadsView` 与 `GroupHeader`，定义间距常量并修正列表行高
- `ios-native/project.yml` - iOS 版本号由 1.65 升至 1.66
- `ios-native/Alma/Agents/AgentsHomeView.swift` - Agents 首页，恢复 `WorkspaceBar` 与 `NeedsYouCard`，简化 `AgentIcon`