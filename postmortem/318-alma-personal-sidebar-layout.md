# Postmortem: Alma 个人页与侧边栏布局调整

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-318 |
| **严重级别** | P2 - 中等（布局与可用性问题） |
| **影响范围** | 所有使用 iPad 或 iPhone Duo 双栏/竖栏布局访问 Alma 个人页的 iOS 用户；手机单栏布局下部分视觉层级受影响 |
| **发生时间** | 2026-11-04 02:51 ~ 2026-11-04 04:10 |
| **持续时间** | 约 1 小时 19 分钟 |
| **修复 Commits** | 6 个 |

## 事故描述

本次事故的核心是 Alma iOS 原生应用中的个人页（PersonalHomeView）与侧边栏入口在多设备形态下的布局和导航适配缺陷。在 iPad 和 iPhone Duo 这类双栏布局中，Alma 个人对话原先完全无法从列表进入：列表仍然作为主页面保留，但没有任何入口可以打开个人对话、Routines 或规则页面。用户无法在双栏模式下向 Alma 发送任务，也无法查看或运行 Routines。

首次提交（`c605bcf7`）引入了 `PersonalRoute.home` 路由，并在列表顶部增加了一个固定的 Alma 行作为入口。但这一行最初使用了与普通聊天行相似的样式，随后在后续提交中经历了从“App 图标 + 副标题”到“GroupHeader 样式”，再到“Alma 头像 + 文本”的多次反复调整。与此同时，个人页顶部的导航栏、Mascot 吉祥物、Chat/Routines 切换器以及搜索按钮的布局也进行了多次重构：Mascot 从切换器下方移到上方，名称标签被移除，双栏场景下侧边栏一度拆出 Routines 独立行，随后又回归单行。

最后一个提交（`cec50fd2`）专门解决了 Duo 竖栏模式下导航栏缺失的问题：在竖屏 Duo 上，系统将导航栏竖立在右边缘，个人页原先的浮动按钮布局无法兼顾该场景，因此最终将 Chat、Routines 和 About you 移入导航栏工具栏。整个修复过程暴露了多设备形态布局设计的职责划分不清、视觉规范不统一以及缺乏跨形态测试的问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 02:51 | 修复 iPad 或 Duo 无法从固定的 Alma 行进入个人对话的问题 | `c605bcf7` |
| 2026-11-04 03:09 | 调整个人页浮动布局与侧边栏行样式，补充列按钮 | `3ffced15` |
| 2026-11-04 03:33 | 调整头部层级：Alma 置顶，Chat/Routines 切换器移到其下方 | `fdc9a043` |
| 2026-11-04 03:37 | 移除 Mascot 名称标签，仅保留面部状态 | `43e1bca4` |
| 2026-11-04 03:57 | 双栏列表中将 Alma 头像与 Routines 拆为侧边栏前两行，添加头像资源 | `d0edfe4d` |
| 2026-11-04 04:10 | 适配 Duo 竖栏导航栏，恢复单行 Alma 头像入口，导航按钮移入工具栏 | `cec50fd2` |

## 根因分析

### 问题 1: PersonalRoute 路由判定遗漏分栏场景，导致双栏下个人页完全不可达

**文件**: `ios-native/Alma/Personal/PersonalHomeView.swift`、`ios-native/Alma/Threads/ThreadsView.swift`

**问题**：`PersonalRoute` 最初只包含 `threads` 和 `memory` 两个页面，没有为双栏布局中“列表旁边展示个人对话”这一形态定义路由。`isPersonalPage` 判定函数也因此无法识别新的 `home` 路由。在 `ThreadsView` 的跳转逻辑中，也没有针对个人的固定存储线程（pinned Alma row）设置任何导航目标，`PersonalRoute.home` 不存在时，点击该行不会打开任何内容。

```swift
// 问题代码
static let threads = "alma-route:threads"
static let memory = "alma-route:memory"

static func isPersonalPage(_ id: String) -> Bool { id == threads || id == memory }
```

同时，在 `ThreadsView` 中对个人入口的导航处理缺失：对于 `personalEntryShown` 且固定线程为 Alma 的情况，没有对应的路径设置逻辑。

**修复**：新增 `PersonalRoute.home` 路由，并将该路由纳入 `isPersonalPage` 判定。在 `ThreadsView` 中增加明确的路由分支，当点击固定的 Alma 行时，将当前路径设置为 `[PersonalRoute.home]`，确保双栏布局下也能打开个人对话页面。

```swift
// 修复代码
static let home = "alma-route:home"

static func isPersonalPage(_ id: String) -> Bool { id == threads || id == memory || id == home }
```

```swift
// ThreadsView 中新增的导航处理
// Beside the list it is the pinned Alma row's page.
if personalEntryShown, id == PersonalThread.stored(for: app.pairing?.id) {
    if path != [PersonalRoute.home] { path = [PersonalRoute.home] }
    return
}
```

### 问题 2: PersonalHomeView 导航栏与搜索按钮假设单栏布局，导致分栏下缺少必要的导航控件

**文件**: `ios-native/Alma/Personal/PersonalHomeView.swift`、`ios-native/Alma/Threads/ThreadsView.swift`

**问题**：`PersonalHomeView` 最初的 `onSearch` 是必填闭包，且整个页面通过 `.toolbar(.hidden, for: .navigationBar)` 强制隐藏导航栏。这原本是为手机单栏布局设计的：手机上列表由搜索按钮触发，个人页顶部只需要一个“Chats and search”按钮。但在 iPad 或 Duo 双栏模式下，列表已经在旁边展示，搜索按钮没有意义，而且隐藏导航栏会同时隐藏掉系统提供的侧边栏切换按钮，导致双栏布局无法收起/展开列表。

```swift
// 问题代码
var onSearch: () -> Void
// ...
.toolbar(.hidden, for: .navigationBar)
// ...
GlassCircleButton(symbol: "magnifyingglass",
                  label: "Chats and search",
                  badge: app.agents?.snapshot.anyBlocked == true,
                  action: onSearch)
```

**修复**：将 `onSearch` 改为可选，并根据布局显示不同按钮。在双栏布局下，`onSearch` 为 `nil`，不再显示搜索按钮；随后又引入了 `columnButton`，在浮动头部中放入与侧边栏相关的按钮（如显示/隐藏侧边栏、返回列表），并将导航栏保持隐藏。

```swift
// 修复代码（第一次提交）
var onSearch: (() -> Void)?
// ...
.toolbar(onSearch == nil ? .automatic : .hidden, for: .navigationBar)
// ...
if let onSearch {
    GlassCircleButton(symbol: "magnifyingglass",
                      label: "Chats and search",
                      badge: app.agents?.snapshot.anyBlocked == true,
                      action: onSearch)
}

// 修复代码（第二次提交：进一步提升双栏适配）
var columnButton: PersonalColumnButton?
// ...
.toolbar(.hidden, for: .navigationBar)
// ...
if let onSearch {
    GlassCircleButton(symbol: "magnifyingglass",
                      label: "Chats and search",
                      badge: app.agents?.snapshot.anyBlocked == true,
                      action: onSearch)
} else if let columnButton {
    GlassCircleButton(symbol: columnButton.symbol,
                      label: columnButton.label,
                      action: columnButton.action)
}
```

### 问题 3: 个人页头部层级混乱：Mascot 与 Chat/Routines 切换器顺序错误，并有冗余名称标签

**文件**: `ios-native/Alma/Personal/PersonalHomeView.swift`、`ios-native/Alma/Personal/MascotView.swift`

**问题**：头部布局原先将 `PersonalTabSwitch` 放在 `MascotBadge` 的上方，导致 Alma 吉祥物视觉上被压到切换器下面，无法起到“页面身份”的作用。同时 `MascotBadge` 内部使用了一个胶囊形状的名称标签来显示状态文字，在视觉上显得冗余且与页面整体“浮动、留白”的风格不一致。

```swift
// 问题代码：头部层级
VStack(spacing: 4) {
    PersonalTabSwitch(tab: $tab)
    if tab == .chat {
        MascotBadge(model: threadId.map { app.threadModel(for: $0) })
            .transition(.opacity.combined(with: .scale(scale: 0.9, anchor: .top)))
    }
}

// 问题代码：Mascot 名称标签
VStack(spacing: -4) {
    MascotView(mood: mood, pulse: model?.streamTick ?? 0)
        .frame(width: 84, height: 84)
        .mask(LinearGradient(stops: [.init(color: .black, location: 0.86),
                                     .init(color: .clear, location: 1)],
                             startPoint: .top, endPoint: .bottom))
        .accessibilityHidden(true)
    Text(tag)
        .font(.system(size: 13, weight: .semibold))
        .foregroundStyle(Theme.Personal.ink)
        .contentTransition(.opacity)
        .padding(.horizontal, 10)
        .frame(height: 24)
        .personalGlass(Capsule(), shadow: false)
}
.accessibilityElement(children: .combine)
.animation(.easeOut(duration: 0.2), value: tag)
```

**修复**：调整 VStack 中子视图的顺序，让 `MascotBadge` 置顶，`PersonalTabSwitch` 位于其下；随后移除 `MascotBadge` 中的名称标签，只保留 Mascot 本身，并将状态描述转移到 accessibility label，保证 VoiceOver 可用性。

```swift
// 修复代码：头部层级
VStack(spacing: 8) {
    MascotBadge(model: threadId.map { app.threadModel(for: $0) })
    PersonalTabSwitch(tab: $tab)
}
.padding(.top, -11)

// 修复代码：Mascot 无名称标签
MascotView(mood: mood, pulse: model?.streamTick ?? 0)
    .frame(width: 84, height: 84)
    .mask(LinearGradient(stops: [.init(color: .black, location: 0.8),
                                 .init(color: .clear, location: 1)],
                         startPoint: .top, endPoint: .bottom))
    .accessibilityElement()
    .accessibilityLabel(tag)
```

### 问题 4: 侧边栏 Alma 行设计反复摇摆，视觉规范不明确

**文件**: `ios-native/Alma/Threads/ThreadsView.swift`

**问题**：双栏布局下，Alma 个人入口作为列表第一行展示。最初被实现为一个普通聊天行（App 图标 + 标题 + 副标题），随后被改为 GroupHeader 样式，再后来一度拆为两行（Alma 对话 + Routines），最终又回归为单行且使用半身像 `PersonalEntryRow`。这种反复变更源于对“侧边栏目的地”与“聊天预览”两种模式的区分不清晰，导致在短时间内经历了多次视觉返工。

```swift
// 第一版：普通聊天样式
let row = rowLink(PersonalRoute.home) {
    HStack(spacing: 12) {
        Image("AppIcon-Display")
            .resizable().scaledToFit()
            .frame(width: 36, height: 36)
            .clipShape(RoundedRectangle(cornerRadius: 9, style: .continuous))
            .accessibilityHidden(true)
        VStack(alignment: .leading, spacing: 2) {
            Text("Alma").font(.body.weight(.semibold)).foregroundStyle(Theme.Text.primary)
            Text("Your conversation, background work and routines")
                .font(.subheadline).foregroundStyle(Theme.Text.secondary).lineLimit(1)
        }
        Spacer(minLength: 0)
    }
    .padding(.vertical, 2)
    .pullProbe(true) { pulled(to: $0) }
}
// ...不同 insets/background

// 第二版：GroupHeader 样式
let row = rowLink(PersonalRoute.home) {
    GroupHeader(title: "Alma", symbol: "bubble.left.fill",
                tint: Theme.accent, count: nil, collapsed: nil)
        .pullProbe(true) { pulled(to: $0) }
}
// ...

// 第三版：拆为 Alma + Routines 两行
let rows = SwiftUI.Group {
    personalRow(PersonalRoute.home, inCard: inCard) {
        PersonalSidebarRow(title: "Alma") {
            Image("AlmaAvatar").resizable().interpolation(.high)
        }
        .pullProbe(true) { pulled(to: $0) }
    }
    .accessibilityLabel("Alma, your conversation")
    personalRow(PersonalRoute.routines, inCard: inCard) {
        PersonalSidebarRow(title: "Routines") {
            Image(systemName: "clock.arrow.circlepath")
                .font(.system(size: 14, weight: .medium))
                .foregroundStyle(Theme.Text.secondary)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Theme.Palette.muted)
        }
    }
}
// ...

// 最终版：单行 PersonalEntryRow
let row = rowLink(PersonalRoute.home) {
    PersonalEntryRow()
        .pullProbe(true) { pulled(to: $0) }
}
.accessibilityLabel("Alma, your conversation")
.listRowInsets(Self.rowInsets)
// ...
```

**修复**：最终统一为单行 `PersonalEntryRow`，使用 Alma 的头像（不是裁剪成圆形的头像，而是页面中常见的上半身切图），配合固定的一级文本，形成稳定的侧边栏目的地样式。

### 问题 5: Duo 竖栏模式缺少个人页导航项，导航栏工具栏未适配

**文件**: `ios-native/Alma/Personal/PersonalHomeView.swift`、`ios-native/Alma/Chat/ChatView.swift`

**问题**：iPhone Duo 侧放时，系统会将导航栏竖在右边缘，而不是顶部。个人页此前一直使用 `.toolbar(.hidden, for: .navigationBar)`，导致在 Duo 竖栏模式下既没有 Chat/Routines 切换，也没有 About you 按钮。原先 `d0edfe4d` 提交曾尝试在侧边栏中放入 Routines 行，但该方案在 Duo 竖栏下并不可用：竖栏时列表可能被折叠，用户仍无法访问 Routines。同时，`ChatView` 对个人对话也一直显示标题和模型切换按钮，与 Alma 个人页希望用 Mascot 代替标题的设计不符。

```swift
// 问题代码：个人页隐藏导航栏
.toolbar(.hidden, for: .navigationBar)
// ...
if sidebarTab == nil { PersonalTabSwitch(tab: $ownTab) }

// 问题代码：ChatView 始终显示标题
.navigationTitle(ChatThread.displayTitle(model.title))
// ...
ToolbarItem(placement: .principal) {
    Button { ... } label: { /* 模型切换标题 */ }
}
```

**修复**：引入 `@State private var rail`，通过自定义的 `RailProbe` 检测 Duo 竖栏状态。当检测到竖栏时，显示导航栏并在右上角放入 Chat、Routines 和 About you 的工具栏按钮；非竖栏状态继续隐藏导航栏并使用浮动按钮。`ChatView` 则在 `personalChat` 为 true 时隐藏导航栏标题和 `principal` 位置的模型切换按钮，保持个人页的 Mascot 头部不被普通聊天标题覆盖。

```swift
// 修复代码：PersonalHomeView 竖栏自适应
@State private var rail = false
// ...
.toolbar(rail ? .visible : .hidden, for: .navigationBar)
.toolbar {
    if rail {
        ToolbarItemGroup(placement: .topBarTrailing) {
            railButton(.chat, "Chat", symbol: "bubble.left.and.bubble.right")
            railButton(.routines, "Routines", symbol: "alarm")
        }
        ToolbarItem(placement: .topBarTrailing) {
            Button(action: onMemory) { Image(systemName: "person") }
                .accessibilityLabel("About you")
        }
    }
}
.background(RailProbe(rail: $rail))
// ...
if !rail { PersonalTabSwitch(tab: $tab) }

// 修复代码：ChatView 对个人对话隐藏标题
.navigationTitle(personalChat ? "" : ChatThread.displayTitle(model.title))
// ...
ToolbarItem(placement: .principal) {
    if !personalChat { titleButton }
}
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 多形态布局未纳入初始设计 | `PersonalRoute` 与 `PersonalHomeView` 均假设单栏手机形态，未考虑 iPad/Duo 双栏或竖栏导航 |
| 侧边栏入口视觉规范缺失 | 个人入口行样式未提前定义，导致后续多次视觉返工 |
| 导航栏职责混乱 | 双栏布局中导航栏隐藏/显示的规则不清晰，且未考虑 Duo 竖栏的右边缘导航栏特性 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `c605bcf7` | 修复 iPad 或 Duo 无法从固定 Alma 行进入个人对话的问题，新增 `PersonalRoute.home` 与列表入口 |
| `3ffced15` | 个人页在双栏下浮动显示 Alma 和列按钮；侧边栏行改为 GroupHeader 样式 |
| `fdc9a043` | 调整个人页头部层级：Alma 置顶，Chat/Routines 切换器移到其下方 |
| `43e1bca4` | 移除 Mascot 名称标签，仅保留面部状态并通过 accessibility label 提供描述 |
| `d0edfe4d` | 双栏侧边栏中将 Alma 头像与 Routines 拆为前两行，引入 `PersonalSidebarRow` 和头像资源 |
| `cec50fd2` | 适配 Duo 竖栏导航栏，恢复单行 Alma 头像入口，Chat/Routines/About you 移入工具栏；`ChatView` 对个人对话隐藏标题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能不可用** | 高 | iPad 和 iPhone Duo 用户原先无法从列表进入 Alma 个人对话，无法发送任务或查看 Routines |
| **导航混乱** | 中 | 双栏布局下个人页缺少侧边栏切换/返回按钮，用户难以折叠列表或返回 |
| **视觉不一致** | 中 | Alma 侧边栏行样式在短时间内多次变化，造成视觉不稳定 |
| **垂直方向布局异常** | 低 | Duo 竖栏模式下 Chat/Routines/About you 一度不可达，个人页顶部开关与 Mascot 层级不清晰 |
| **开发返工** | 低 | 6 个提交中多次推翻前次视觉方案，增加了维护成本 |

## 经验教训

### 1. 多形态布局必须纳入初始设计与验收标准

Alma iOS 应用支持 iPhone、iPad、iPhone Duo、折叠、横竖屏等多种布局模式，但本次的 `PersonalRoute` 和个人页入口设计只考虑了单栏手机场景。这导致双栏场景下的功能入口完全缺失，直到用户反馈后才补上。

**行动项**：在需求设计阶段，必须明确列出所有支持的设备形态、方向、折叠状态和导航栏模式，并为每种形态定义页面入口、导航行为和退出路径。

### 2. 视觉组件样式应一次定稿，避免在修复中进行反复试错

侧边栏 Alma 行从普通聊天样式变为 GroupHeader，又变为两行 Rows，最终变为 `PersonalEntryRow`。这种反复变更通常意味着设计规范不明确或未同步给开发。

**行动项**：建立 iOS 组件库和设计令牌，要求新增/修改侧边栏、列表行等通用组件时必须有明确的视觉稿或设计审核，并在 PR 中附上截图，避免开发过程中个人审美决策替换正式设计。

### 3. 导航栏显示/隐藏规则需要统一抽象的适配层

本次修复分散在 `PersonalHomeView`、`ThreadsView`、`ChatView` 三个文件中，导航栏隐藏与否的逻辑依赖 `onSearch`、`columnButton`、`sidebarTab`、`rail` 等多个参数，可读性较差。

**行动项**：抽出一个统一的布局上下文（例如 `PersonalLayoutContext`），集中管理“是否双栏、是否竖栏、是否需要搜索按钮、是否需要列按钮、导航栏是否可见”，各子视图直接读取该上下文，避免通过多个可选参数传递。

### 4. 跨形态的自动化测试不足

本次问题在真机上才暴露，CI 中缺少对 iPad、Duo 等形态的布局快照或导航测试。

**行动项**：为个人页、双栏列表、Duo 竖栏等重点形态添加 UI 快照测试和导航单元测试，并在 CI 中覆盖不同的 `traitCollection` 和尺寸类别。

## 预防措施

### 短期

- [ ] 为 `PersonalRoute.home`、`PersonalRoute.memory` 添加 iPad/Duo 双栏下的导航回归测试
- [ ] 对当前 `PersonalHomeView` 的 `onSearch`、`columnButton`、`rail` 状态组合进行梳理，消除无效组合
- [ ] 补充 Duo 竖栏和折叠模式下手动验收清单
- [ ] 将本次 6 个提交中的视觉变更整理成统一的 Alma 个人页双栏设计规范文档

### 长期

- [ ] 引入 `PersonalLayoutContext` 作为个人页布局的唯一来源，替代多个布尔值和可选闭包
- [ ] 建立 iOS 多形态 UI 快照测试框架，覆盖 iPad、Duo、折叠、横竖屏等关键场景
- [ ] 引入设计令牌与组件库，新增侧边栏目的地、导航栏按钮等必须走设计评审
- [ ] 完善设备形态枚举（如 `TwoColumnMode`、`RailMode`、`SingleColumnMode`），为后续功能提供统一输入

## 相关文档

- `ios-native/Alma/Personal/PersonalHomeView.swift` - Alma 个人页主体，头部、导航栏、Mascot 与 Routines 切换逻辑
- `ios-native/Alma/Threads/ThreadsView.swift` - 线程列表与侧边栏入口，Alma 行的渲染与路由处理
- `ios-native/Alma/Personal/MascotView.swift` - Alma Mascot 头像与状态表现
- `ios-native/Alma/Chat/ChatView.swift` - 聊天视图，个人对话下的标题/模型切换按钮隐藏
- `ios-native/Alma/Resources/Assets.xcassets/AlmaAvatar.imageset/Contents.json` - 新增 Alma 头像资源索引
- `ios-native/Alma/Resources/Assets.xcassets/AlmaAvatar.imageset/AlmaAvatar.png` - 新增 Alma 头像图片资源