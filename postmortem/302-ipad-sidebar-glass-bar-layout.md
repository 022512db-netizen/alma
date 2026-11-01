# Postmortem: 侧边栏玻璃栏布局修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-302 |
| **严重级别** | P2 - 中等（用户体验 / 界面布局缺陷） |
| **影响范围** | 所有使用 iPad 分屏侧边栏、iPad mini 或展开态 iPhone Duo 的 Alma 用户；影响线程列表导航栏（玻璃栏）布局与工具栏可达性 |
| **发生时间** | 2026-11-01 20:53 ~ 2026-11-01 21:57 (+0800) |
| **持续时间** | 约 1 小时 03 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

本次事故是 iPad 侧边栏“玻璃栏”导航栏布局的一次迭代修复过程。问题最初表现为：在 iPad 分屏侧边栏中，导航栏没有足够空间同时容纳标题 `Alma` 和路由图标，标题被系统裁剪，路由图标被挤压到两个玻璃组之间，位置偏离中心；同时标题被下移到搜索字段下方的 `RouteHeading` 区域，占用列表空间。

第一次修复 `66421a07` 移除了搜索字段下方的标题区，并将路由图标（Wi-Fi/globe）移入前导 `ToolbarItem`，意图让它“加入前导组”。但该做法在 iPadOS 27 上导致前导组过载，把 Agents（herdr）按钮挤入溢出 `…` 菜单，降低了常用操作的可达性。

第二次修复 `15dddab6` 将路由图标从前导组移回导航栏 `principal` 位置，并新增 `glyphOnly` 模式，只渲染路由图标而不渲染被裁剪的 `Alma` 文本，使图标在两组玻璃按钮之间保持居中。

第三次修复 `51c3f0d4` 解决窄侧边栏（<330pt，如 iPad mini、展开态 iPhone Duo）的溢出问题：将 Settings 与 Control Computer 合并到一个 `Menu` 中，并让路由图标在这种极窄场景下主动让位，确保 Agents 和 New Chat 仍可一键触达。

这是一次纯 UI 布局与可用性缺陷，不涉及数据丢失、崩溃或安全问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-01 20:53 | 首次修复：移除搜索字段下方标题区，将路由图标加入前导工具栏组 | `66421a07` |
| 2026-11-01 21:23 | 第二次修复：将路由图标从前导组移回 `principal` 居中，新增 `glyphOnly` 模式 | `15dddab6` |
| 2026-11-01 21:57 | 第三次修复：针对 <330pt 窄侧边栏合并 Settings 与 Control Computer 菜单，保持 Agents/New Chat 一键可达 | `51c3f0d4` |

## 根因分析

本次缺陷不是单一根因，而是在连续修复过程中逐步暴露出的三层问题：前导组职责划分错误、标题渲染 API 缺少“仅图标”能力、以及静态工具栏在窄宽度下没有自适应策略。

### 问题 1: 路由图标被塞进前导组，破坏玻璃组平衡并导致 Agents 按钮溢出

**文件**: `ios-native/Alma/Threads/ThreadsView.swift`

**问题**：第一次修复 `66421a07` 将原本在 `RouteHeading` 中显示的路由图标移除，并新增为 `.topBarLeading` 的 `ToolbarItem`。这使前导玻璃组从两个操作按钮（Settings、Control Computer）变成三个项目（增加 Wi-Fi/globe 状态指示）。路由图标本质上是状态提示，不是用户操作；把它放入前导组后，iPadOS 27 在窄 Sidebar 中因空间不足，将 trailing 组的 Agents 按钮推入溢出 `…` 菜单。该做法既破坏了玻璃组的视觉平衡，也降低了 Agents 的入口可达性。

**问题代码**（`66421a07` 新增，后被 `15dddab6` 移除）：

```swift
if split, let route = app.shownRoute {
    ToolbarItem(placement: .topBarLeading) {
        Image(systemName: route == .direct ? "wifi" : "globe")
            .foregroundStyle(.secondary)
            .accessibilityLabel(route == .direct ? "Local network" : "Via relay")
    }
}
```

**修复**：`15dddab6` 删除该 `ToolbarItem`，将路由图标重新交给导航栏 `principal` 区域承载：

```swift
// ThreadsView.swift
.routeTitle("Alma", menuShown: false, glyphOnly: split) { EmptyView() }
```

同时恢复前导组为仅包含 Settings 与 Control Computer 两个操作按钮，使玻璃组恢复为两个清晰的 glass groups。

---

### 问题 2: 标题渲染 API 缺少“仅图标”模式，导致图标无法在 principal 中单独居中

**文件**: `ios-native/Alma/App/RouteTitle.swift`

**问题**：在窄 Sidebar 中，`Alma` 文本会被裁剪，并把路由图标推向一侧，使其无法在两组玻璃按钮之间居中。旧 `routeTitle` 只有 `inHeading` 一种布尔状态：

- `inHeading == true`：在 `principal` 中放置一个 1x1 透明占位，真正的标题由内容区的 `RouteHeading` 渲染；
- `inHeading == false`：在 `principal` 中渲染完整标题。

第一次修复移除 `RouteHeading` 后，继续使用 `inHeading: split`，导致 `principal` 只有占位，路由图标没有合适位置，才被迫加入前导组。要解决“只显示路由图标、不显示标题文本”的需求，旧 API 本身没有对应模式。

**问题代码**（`15dddab6` 之前）：

```swift
ToolbarItem(placement: .principal) {
    if inHeading {
        ZStack {
            // Holds the place, or the bar draws the title itself.
            Color.clear.frame(width: 1, height: 1).accessibilityHidden(true)
            // ...
        }
    } else {
        // 完整标题标题渲染
    }
}
```

**修复**：新增 `glyphOnly` 参数与专用 `RouteGlyph` 视图，使窄 Sidebar 可以在 `principal` 中只渲染路由图标：

```swift
ToolbarItem(placement: .principal) {
    if glyphOnly {
        RouteGlyph(route: route)
    } else if inHeading {
        ZStack {
            Color.clear.frame(width: 1, height: 1).accessibilityHidden(true)
            // ...
        }
    } else {
        // 完整标题标题渲染
    }
}
```

新增 `RouteGlyph`：

```swift
private struct RouteGlyph: View {
    let route: TunnelRoute?

    var body: some View {
        ZStack {
            Color.clear.frame(width: 1, height: 1).accessibilityHidden(true)
            if let route {
                Image(systemName: route == .direct ? "wifi" : "globe")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(.secondary)
                    .transition(.opacity)
                    .accessibilityLabel(route == .direct ? "Local network" : "Via relay")
            }
        }
        .animation(Motion.snappy, value: route)
    }
}
```

同时扩展 `routeTitle` 签名：

```swift
func routeTitle<M: View>(
    _ title: String,
    menuShown: Bool,
    inHeading: Bool = false,
    headingGone: Bool = false,
    glyphOnly: Bool = false,
    mark: String? = nil,
    @ViewBuilder menu: @escaping () -> M
) -> some View
```

---

### 问题 3: 极窄侧边栏静态工具栏无宽度自适应，所有按钮被系统折叠进 `…`

**文件**: `ios-native/Alma/Threads/ThreadsView.swift`

**问题**：在 `listWidth < 330` 的窄 Sidebar（例如展开态 iPhone Duo、iPad mini 的 298pt 侧边栏）中，导航栏需要容纳 Settings、Control Computer、Agents、New Chat 以及路由图标/标题。iOS 27 的工具栏溢出策略会把所有 `ToolbarItem` 折叠进一个 `…` 菜单，导致 Agents 和 New Chat 从一键直达变成二次进入，严重降低主操作效率。

第三次修复引入了 `narrowBar` 自适应判断：

```swift
private var narrowBar: Bool { split && listWidth < 330 }
```

**问题代码**（`51c3f0d4` 之前，极窄栏下固定渲染两个 leading 按钮）：

```swift
ToolbarItem(placement: .topBarLeading) {
    Button { showSettings = true } label: { Image(systemName: "gearshape") }
}
ToolbarItem(placement: .topBarLeading) {
    Button {
        Haptics.selection()
        desktop = ScreenLiveModel(app: app)
    } label: {
        Image(systemName: "display")
    }
    .accessibilityLabel("Control Computer")
    .disabled(!app.status.isOnline)
}
```

同时以前的路由标题调用：

```swift
.routeTitle("Alma", menuShown: false, glyphOnly: split) { EmptyView() }
```

**修复**：在 `narrowBar` 模式下，将 Settings 与 Control Computer 合并到一个 `Menu` 中，减少一个 leading `ToolbarItem`；同时让路由图标主动让位：

```swift
.routeTitle("Alma", menuShown: false, inHeading: narrowBar, glyphOnly: split && !narrowBar) { EmptyView() }
```

工具栏渲染改为：

```swift
if narrowBar {
    // Settings 与 Control Computer 共用一个 gear 菜单，
    // 让 Agents 和 New Chat 保持在 bar 中，一键可达。
    ToolbarItem(placement: .topBarLeading) {
        Menu {
            Button { showSettings = true } label: { Label("Settings", systemImage: "gearshape") }
            Button {
                Haptics.selection()
                desktop = ScreenLiveModel(app: app)
            } label: {
                Label("Control Computer", systemImage: "display")
            }
            .disabled(!app.status.isOnline)
        } label: {
            Image(systemName: "gearshape")
        }
        .accessibilityLabel("Settings")
    }
} else {
    ToolbarItem(placement: .topBarLeading) {
        Button { showSettings = true } label: { Image(systemName: "gearshape") }
    }
    ToolbarItem(placement: .topBarLeading) {
        Button {
            Haptics.selection()
            desktop = ScreenLiveModel(app: app)
        } label: {
            Image(systemName: "display")
        }
        .accessibilityLabel("Control Computer")
        .disabled(!app.status.isOnline)
    }
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `66421a07` | 移除搜索字段下方的 `RouteHeading`，将路由图标加入前导玻璃组 |
| `15dddab6` | 新增 `glyphOnly` 模式，将路由图标从前导组移回 `principal` 居中 |
| `51c3f0d4` | 增加 `narrowBar` 自适应，合并 Settings/Control Computer 菜单，保护主操作按钮 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **布局错位** | 中 | 路由图标在玻璃组之间偏离中心，或出现在前导组中，破坏视觉平衡 |
| **可达性下降** | 中 | 第一次修复后 Agents（herdr）按钮在 iPadOS 27 中被挤入 `…` 溢出菜单，用户需要多点一次 |
| **窄屏可用性** | 中 | iPad mini、展开态 iPhone Duo 等 <330pt 侧边栏中，所有工具栏按钮可能被折叠为单一 `…` 菜单 |
| **视觉缺陷** | 低 | `Alma` 文本在窄栏中被裁剪，路由图标无法稳定居中 |
| **辅助功能** | 低 | 路由图标的 `accessibilityLabel` 需要保持正确，合并菜单后需避免语义混淆 |

本次事故未造成数据丢失、崩溃或安全影响。

## 经验教训

### 1. 状态指示图标不应混入操作按钮组

路由图标只是网络连接方式的视觉提示，不是可点击操作。将它放入 `.topBarLeading` 操作组，不仅混淆了按钮职责，还导致前导组过载。状态提示应放在 `principal` 或其他非交互区域。

**行动项**：审查所有 iOS 工具栏，确保 `.topBarLeading` / `.topBarTrailing` 只放置可交互操作；状态指示物统一使用 `principal` 或独立非交互区域。

### 2. 当现有 UI API 无法表达所需模式时，优先扩展 API，而不是在调用侧绕过

第一次修复在 `routeTitle` 缺乏“仅图标”模式的情况下，把路由图标塞进前导组，绕过了导航栏标题系统。第二次修复通过新增 `glyphOnly` 参数和 `RouteGlyph` 组件，从根上解决了渲染能力不足的问题。

**行动项**：对 SwiftUI modifier 和通用组件，遇到“差一种渲染模式”的情况时，优先扩展组件参数，避免把显示职责转移给调用方或无关 `ToolbarItem`。

### 3. 布局修复必须在目标设备矩阵上验证

第一次修复只验证了常规 iPad Sidebar，未覆盖 iPadOS 27.2、iPad mini 和 iPhone Duo 等窄栏设备。结果第一次修复引入了 Agents 溢出，直到第二次才被发现；第二次仍遗留 <330pt 极窄栏溢出，直到第三次才解决。

**行动项**：建立 iOS 工具栏/侧边栏设备矩阵测试，至少覆盖 298pt iPad mini、常规 340pt Sidebar、展开态 iPhone Duo，并显式验证工具栏是否出现 `…` 折叠。

## 预防措施

### 短期

- [ ] 为 `ThreadsView` 添加三种宽度场景的 UI 快照测试：非 split、split 且 >=330pt、split 且 <330pt。
- [ ] 在 CI 中增加 iPadOS 27.2 模拟器上的 `ThreadsView` 工具栏回归测试，验证 Agents 与 New Chat 未被折叠到溢出菜单。
- [ ] 审查所有 `.topBarLeading`/`.topBarTrailing` 使用，标记状态指示与操作按钮混用的位置。

### 长期

- [ ] 抽出一个自适应工具栏组件，根据可用宽度和 `ViewThatFits` 自动选择完整按钮