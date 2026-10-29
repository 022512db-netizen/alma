# Postmortem: iPad 界面布局与侧边栏显示问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-292 |
| **严重级别** | P2 - 中等（界面布局与视觉显示异常） |
| **影响范围** | 所有在 iPad 上使用分栏布局、侧边栏、Control Computer 或 Workspace 的用户 |
| **发生时间** | 2026-10-30 01:12:48 ~ 2026-10-30 01:12:52 |
| **持续时间** | 约 4 秒（两个修复提交同时合入） |
| **修复 Commits** | 2 个 |

## 事故描述

iPad 原生客户端存在两类相互独立的界面适配缺陷。

第一类缺陷与 **iPad 上的 Sheet 呈现方式** 有关。在 iPad 常规宽度（`regular` size class）下，SwiftUI 的原生 `.sheet` 不会像 iPhone 那样从底部弹出并占据整个屏幕，而是显示为居中的小尺寸表单卡片。`Control Computer`（远程桌面）和 `Workspace` 这两个功能因此被严重压缩——远程桌面几乎被缩小到“邮票大小”，用户几乎无法查看和操作远程电脑；Workspace 的工作区也被局限在一个小型卡片中，极大降低了可用性。

第二类缺陷集中在 **iPad 侧边栏的显示与视觉表现**。侧边栏在用户每次选择聊天后会被系统自动收起，随后又重新滑出，造成明显的视觉跳动和交互不稳定。同时，侧边栏及其顶部栏、列表行使用了为 iPhone 页面设计的不透明背景，遮盖了 iPad 侧边栏的系统玻璃面板效果；列表行还自定义了行背景，导致系统选中的高亮样式无法正确绘制。

这是一个典型的平台适配缺陷：代码默认了 iPhone 与 iPad 的行为一致，未根据 `horizontalSizeClass` 和系统容器上下文进行区分处理。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-30 01:12:48 | fix(ios): iPad — Control Computer and the workspace fill the screen | `be2f4aae` |
| 2026-10-30 01:12:52 | fix(ios): iPad — the sidebar stays put when a chat is picked, and is the system's glass | `f7376492` |

## 根因分析

### 核心问题：对 SwiftUI 在不同 Size Class 下默认行为的错误假设

两个修复提交指向同一类根因：代码在 iPad 常规宽度（`horizontalSizeClass == .regular`）下，错误地假设 SwiftUI 系统组件会保持与 iPhone 相同的默认表现。实际表现如下：

- `.sheet` 在 iPad regular 宽度下是居中小卡片，而不是全屏页面。
- `NavigationSplitView` 在未绑定列可见性时，会根据系统默认行为自动收起侧边栏。
- 侧边栏运行在系统玻璃材质容器中，但公共列表背景仍使用不透明页面背景。

下面逐项拆解具体问题。

### 问题 1：使用 `.sheet` 在 iPad 常规宽度下将远程桌面与 Workspace 缩小为小卡片

**文件**：`ios-native/Alma/Agents/AgentPaneView.swift`、`ios-native/Alma/Chat/ChatView.swift`

**问题**：
`AgentPaneView` 和 `ChatView` 都直接使用 SwiftUI 原生 `.sheet`。在 iPhone 或 compact 宽度下，`.sheet` 从底部弹出并接近全屏；然而在 iPad regular 宽度下，SwiftUI 会将其渲染为居中的表单卡片，尺寸远小于全屏。对于普通表单来说这可能还能接受，但 `Control Computer` 是远程桌面视图，`Workspace` 是需要大量空间的编辑工作区，两者被挤在小卡片中后几乎无法使用。

```swift
// 问题代码 - AgentPaneView.swift
.sheet(item: $desktop) { desktop in
    NavigationStack {
        ScreenLiveView(live: desktop)
            .navigationTitle("Computer")
    }
}

// 问题代码 - ChatView.swift
.sheet(isPresented: $showWorkspace, onDismiss: { workspaceTab = DevFlags.workspaceTab }) {
    WorkspaceSheet(ws: model.workspace, tab: $workspaceTab, onImageEdit: applyWorkspaceImageEdit)
}
```

**修复**：
新增一个自适应 modifier `pageSheet`，在 iPad regular 宽度下使用 `fullScreenCover`，在 compact 宽度下继续使用 `.sheet`。`Control Computer` 与 `Workspace` 均改用该 modifier。

```swift
// 修复代码 - AgentPaneView.swift
.pageSheet(item: $desktop) { desktop in
    NavigationStack {
        ScreenLiveView(live: desktop)
            .navigationTitle("Computer")
    }
}

// 修复代码 - ChatView.swift
.pageSheet(isPresented: $showWorkspace, onDismiss: { workspaceTab = DevFlags.workspaceTab }) {
    WorkspaceSheet(ws: model.workspace, tab: $workspaceTab, onImageEdit: applyWorkspaceImageEdit)
}
```

新增文件 `ios-native/Alma/Design/PageSheet.swift`：

```swift
import SwiftUI

// A sheet that is a page of its own: on a phone the usual sheet, on an
// iPad the whole screen. A regular-width .sheet is a small form card in
// the middle, which shrinks a remote desktop to a postage stamp.

extension View {
    func pageSheet<Item: Identifiable, Content: View>(item: Binding<Item?>, @ViewBuilder content: @escaping (Item) -> Content) -> some View {
        modifier(PageSheetItem(item: item, page: content))
    }

    func pageSheet<Content: View>(isPresented: Binding<Bool>, onDismiss: (() -> Void)? = nil, @ViewBuilder content: @escaping () -> Content) -> some View {
        modifier(PageSheetFlag(isPresented: isPresented, onDismiss: onDismiss, page: content))
    }
}

private struct PageSheetItem<Item: Identifiable, Page: View>: ViewModifier {
    @Binding var item: Item?
    let page: (Item) -> Page
    @Environment(\.horizontalSizeClass) private var sizeClass

    func body(content: Content) -> some View {
        if sizeClass == .regular {
            content.fullScreenCover(item: $item, content: page)
        } else {
            content.sheet(item: $item, content: page)
        }
    }
}

private struct PageSheetFlag<Page: View>: ViewModifier {
    @Binding var isPresented: Bool
    let onDismiss: (() -> Void)?
    let page: () -> Page
    @Environment(\.horizontalSizeClass) private var sizeClass

    func body(content: Content) -> some View {
        if sizeClass == .regular {
            content.fullScreenCover(isPresented: $isPresented, onDismiss: onDismiss, content: page)
        } else {
            content.sheet(isPresented: $isPresented, onDismiss: onDismiss, content: page)
        }
    }
}
```

### 问题 2：`NavigationSplitView` 未控制列可见性，每次选择聊天后侧边栏自动收起

**文件**：`ios-native/Alma/Threads/ThreadsView.swift`

**问题**：
`ThreadsView` 在 iPad regular 宽度下使用 `NavigationSplitView` 实现“列表 + 详情”两列布局。但代码没有显式绑定 `columnVisibility`。SwiftUI 的 `NavigationSplitView` 在用户选择一列进入详情时，会根据系统默认行为自动调整列可见性；在该场景下表现为每次选择聊天后侧边栏先隐藏，再滑回，造成明显的视觉跳动和交互不稳定。此外，没有设置 `navigationSplitViewStyle`，在竖屏时列表可能以浮层形式覆盖在页面之上，而不是稳定地并排显示。

```swift
// 问题代码
NavigationSplitView {
    Group {
        if inAgents { agentsList } else { threadList }
    }
} detail: {
    // detail content...
}
```

**修复**：
显式维护一个 `@State` 列可见性状态，并将其绑定到 `NavigationSplitView`。同时指定 `.navigationSplitViewStyle(.balanced)`，确保在 vertical 或 regular 场景下列表与页面保持并排，而不是变成覆盖层。

```swift
// 修复代码
@State private var columns: NavigationSplitViewVisibility = .all

NavigationSplitView(columnVisibility: $columns) {
    Group {
        if inAgents { agentsList } else { threadList }
    }
} detail: {
    // detail content...
}
.navigationSplitViewStyle(.balanced)
```

### 问题 3：侧边栏背景被不透明页面色遮盖，破坏了系统玻璃面板效果

**文件**：`ios-native/Alma/Agents/AgentsHomeView.swift`、`ios-native/Alma/Threads/ThreadsView.swift`

**问题**：
Agents 列表和 Threads 列表在 iPhone 上作为主页面时，需要一个不透明背景来保证内容可读性。但当它们出现在 iPad 的侧边栏中时，系统已经提供了玻璃材质背景。原代码在所有场景下都强制应用 `Theme.Surface.background`，导致侧边栏的不透明色覆盖了系统玻璃面板，视觉风格与 iPad 系统体验不一致。

```swift
// 问题代码 - AgentsHomeView.swift
.background(Theme.Surface.background.ignoresSafeArea())

// 问题代码 - ThreadsView.swift
.background(Theme.Surface.background.ignoresSafeArea())

// 问题代码 - ThreadsView.swift 顶部栏
.background(Theme.Surface.background, ignoresSafeAreaEdges: [])
```

**修复**：
在侧边栏或 split 场景下不再绘制不透明背景，而是交由系统玻璃面板处理；非侧边栏场景保持原有背景。

```swift
// 修复代码 - AgentsHomeView.swift
// 在 iPad 侧边栏中，系统玻璃面板就是背景
.background { if sidebarSelection == nil { Theme.Surface.background.ignoresSafeArea() } }

// 修复代码 - ThreadsView.swift 列表
.background { if !split { Theme.Surface.background.ignoresSafeArea() } }

// 修复代码 - ThreadsView.swift 顶部栏
.background(split ? .clear : Theme.Surface.background, ignoresSafeAreaEdges: [])
```

### 问题 4：列表行自定义背景覆盖系统选中高亮

**文件**：`ios-native/Alma/Threads/ThreadsView.swift`

**问题**：
Threads 列表中，非卡片行使用了自定义 `.listRowBackground(Color.clear)`。在 iPhone 页面视图中这可以避免多余背景；但在 iPad 侧边栏中，该自定义背景会替代系统的行背景绘制流程，导致系统选中的高亮效果无法正确显示。

```swift
// 问题代码
.listRowBackground(inCard ? Theme.Surface.card : Color.clear)
```

**修复**：
在侧边栏场景下，将行背景设置为 `nil`，让系统绘制默认的行背景和选中高亮；在非侧边栏场景下继续使用 `Color.clear`。由于 `nil` 和 `Color.clear` 返回类型不同，代码使用 `AnyView` 包装非 nil 情况。

```swift
// 修复代码
// 在 iPad 侧边栏中，系统绘制选中行的高亮
.listRowBackground(inCard ? AnyView(Theme.Surface.card) : split ? nil : AnyView(Color.clear))
```

### 问题 5：侧边栏列表未使用原生 `.sidebar` 样式

**文件**：`ios-native/Alma/Threads/ThreadsView.swift`

**问题**：
`threadsListStyle` 只根据 `grouped` 决定使用 `.insetGrouped` 还是默认列表样式。在 iPad 侧边栏的 Recents 未分组列表中，默认 plain 列表样式无法提供系统侧边栏的标准外观和选中效果。

```swift
// 问题代码
func threadsListStyle(grouped: Bool) -> some View {
    if grouped {
        listStyle(.insetGrouped).listSectionSpacing(GroupHeader.cardGap)
        // ...
    } else {
        // default list style
    }
}
```

**修复**：
新增 `sidebar` 参数，在侧边栏且非分组时使用 `.sidebar` 列表样式。

```swift
// 修复代码
func threadsListStyle(grouped: Bool, sidebar: Bool) -> some View {
    if sidebar && !grouped {
        listStyle(.sidebar)
    } else if grouped {
        listStyle(.insetGrouped).listSectionSpacing(GroupHeader.cardGap)
        // ...
    }
}
```

调用处同步修改：

```swift
.threadsListStyle(grouped: showsGroups, sidebar: split)
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `be2f4aae` | fix(ios): iPad — Control Computer and the workspace fill the screen |
| `f7376492` | fix(ios): iPad — the sidebar stays put when a chat is picked, and is the system's glass |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **远程桌面不可用** | 高 | iPad 上 Control Computer 被缩小为小卡片，远程桌面几乎无法查看和操作 |
| **Workspace 可用性下降** | 中 | Workspace 被限制在居中小卡片中，编辑区域严重受限 |
| **侧边栏交互异常** | 高 | 用户每次选择聊天后侧边栏自动收起再滑回，产生视觉跳动和操作不稳定 |
| **系统玻璃效果消失** | 低 | 侧边栏被不透明页面背景覆盖，破坏 iPad 系统原生视觉风格 |
| **选中高亮异常** | 低 | 自定义行背景覆盖系统选中高亮，用户难以识别当前选中项 |
| **列表样式不统一** | 低 | 侧边栏未使用原生 `.sidebar` 样式，视觉与系统标准不一致 |

## 经验教训

### 1. 自适应 UI 必须显式处理 Size Class，不能假设系统组件在所有设备上表现一致

SwiftUI 在 iPhone 和 iPad 上的 `.sheet`、`NavigationSplitView` 等组件默认行为存在显著差异。仅依赖默认实现会导致 iPad 上出现“看起来正确，但尺寸和交互完全错误”的问题。

**行动项**：对所有 `.sheet`、`.fullScreenCover`、`NavigationSplitView` 等系统容器组件进行 `horizontalSizeClass` 维度的审查，建立自适应呈现规范。

### 2. 系统容器状态应由应用显式持有，不能完全依赖系统默认自动行为

`NavigationSplitView` 的列可见性自动管理在部分场景下会引发不符合预期的收起和弹出。应用需要绑定 `columnVisibility`，并明确指定 `navigationSplitViewStyle`。

**行动项**：在所有使用 `NavigationSplitView` 的页面中，统一显式绑定列可见性并设置合适的分栏样式，避免系统自动行为干扰用户操作。

### 3. 在系统玻璃材质环境中，背景必须根据容器上下文条件渲染

同一列表组件可能同时出现在 iPhone 主页面和 iPad 侧边栏中。前一种场景需要不透明背景，后一种场景则需要保留系统玻璃背景。通过“一处背景写死”会导致视觉风格错误。

**行动项**：审查所有 `background(Theme.Surface...)` 的使用点，根据 `split`、`sidebarSelection` 等上下文条件区分渲染。将这类条件封装成可复用的背景 modifier，避免分散判断。

## 预防措施

### 短期

- [ ] 审查所有 `.sheet` 调用点在 iPad regular 宽度下的呈现，将需要全屏的场景迁移至 `pageSheet`
- [ ] 在项目所有 `NavigationSplitView` 中显式绑定 `columnVisibility`，并明确指定 `navigationSplitViewStyle`
- [ ] 审查所有侧边栏路径中的 `background` 和 `listRowBackground`，确保不会覆盖系统玻璃与系统选中高亮
- [ ] 为 iPad 侧边栏和 sheet 呈现添加 UI 回归测试

### 长期

- [ ] 将 `PageSheet`、侧边栏背景、行背景等自适应行为沉淀为设计系统组件，禁止业务页面直接使用原生 `.sheet` 或硬编码背景值
- [ ] 增加 iPad 多任务窗口尺寸、横竖屏状态下的 SwiftUI 快照测试
- [ ] 将「iPhone / iPad regular / iPad compact」作为 UI 代码评审和测试的强制检查清单，避免再次出现同类适配缺陷

## 相关文档

- `ios-native/Alma/Design/PageSheet.swift` - 新增自适应 `pageSheet` modifier，按 size class 选择 `fullScreenCover` 或 `sheet`
- `ios-native/Alma/Agents/AgentPaneView.swift` - Control Computer 由 `.sheet` 迁移至 `.pageSheet`
- `ios-native/Alma/Chat/ChatView.swift` - Workspace 由 `.sheet` 迁移至 `.pageSheet`
- `ios-native/Alma/Threads/ThreadsView.swift` - 侧边栏列可见性、列表样式、背景与行背景修复
- `ios-native/Alma/Agents/AgentsHomeView.swift` - Agents 列表在侧边栏中的背景处理修复