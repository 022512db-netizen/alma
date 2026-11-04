# Postmortem: iOS 代理组件视图崩溃冻结修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-322 |
| **严重级别** | P1 - 高（应用崩溃/主线程冻结） |
| **影响范围** | 所有使用 iOS 代理面板（Agent Pane）的用户，尤其是查看图片/文件预览或实时终端输出的用户 |
| **发生时间** | 2026-11-04 06:38 ~ 2026-11-04 08:15 |
| **持续时间** | 约 1 小时 37 分钟（修复提交时间区间） |
| **修复 Commits** | 2 个 |

## 事故描述

iOS 客户端出现了两个相互独立但同样影响核心体验的严重问题：

1. **应用崩溃**：当用户在代理面板中查看图片或文件预览，并将应用切至后台时，系统会对场景快照（snapshot）进行布局。在布局过程中，SwiftUI 尝试读取一个未注入到视图环境中的 `Lightbox` 可观察对象。由于该对象被声明为**非可选**，读取缺失的观察对象会直接导致崩溃。TestFlight 报告显示该问题在 iPad 7th gen（iOS 18.7）上可稳定复现。

2. **主线程冻结**：实时终端屏幕在渲染时，将所有输出行合成为一个巨大的 `Text` 视图。每次 Mac 端推送新帧（每 280 毫秒）或在命令输入框中键入字符时，SwiftUI 都会重新布局整个文本。在 M5 模拟器上单帧布局耗时约 290 毫秒，在 iPhone 13 Pro 上更是数倍于此，导致主线程持续过载，设备无法响应触摸，用户报告称“终端太容易卡死了” / “终端终于卡死”。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 06:38 | 修复实时终端屏幕冻结问题 | `e31d95d9` |
| 2026-11-04 08:15 | 修复视图环境缺失 Lightbox 导致的崩溃 | `08ce2f39` |

## 根因分析

### 问题 1：非可选 Environment 对象在缺少注入时导致崩溃

**文件**: `ios-native/Alma/Agents/AgentPaneView.swift`, `ios-native/Alma/Artifacts/FilePreviewView.swift`

**问题**：SwiftUI 的 `@Environment` 属性包装器在读取时，如果环境中没有注入对应类型的对象，且属性类型为非可选，会触发 `fatalError`。在正常使用中，`Lightbox` 通过 `.environment()` 注入，但当应用进入后台时，系统对场景快照布局一个宿主视图（hosted view），此时该视图的环境可能不包含 `Lightbox`。之前的代码将 `Lightbox` 声明为非可选，一旦在该场景下读取就会崩溃。

```swift
// 问题代码 - AgentPaneView.swift
@Environment(Lightbox.self) private var lightbox
// ...
.onAppear { [model] in lightbox.gallery = { model.items.flatMap(\.imageURLs) } }

// 问题代码 - AgentComposer
@Environment(Lightbox.self) private var lightbox
// ...
.onChange(of: lightbox.draft?.id, initial: true) {
    guard let result = lightbox.draft?.result else { return }
    lightbox.draft = nil
    // ...
}

// 问题代码 - FilePreviewView.swift
@Environment(Lightbox.self) private var lightbox
// ...
lightbox.show(image, url: path)
```

**修复**：将 `Lightbox` 环境对象改为可选类型，所有访问均使用可选链或 `guard let`。这样即使环境缺失，也只会跳过操作而不会崩溃。

```swift
// 修复代码 - AgentPaneView.swift
@Environment(Lightbox.self) private var lightbox: Lightbox?
// ...
.onAppear { [model] in lightbox?.gallery = { model.items.flatMap(\.imageURLs) } }

// 修复代码 - AgentComposer
@Environment(Lightbox.self) private var lightbox: Lightbox?
// ...
.onChange(of: lightbox?.draft?.id, initial: true) {
    guard let lightbox, let result = lightbox.draft?.result else { return }
    lightbox.draft = nil
    // ...
}

// 修复代码 - FilePreviewView.swift
@Environment(Lightbox.self) private var lightbox: Lightbox?
// ...
lightbox?.show(image, url: path)
```

### 问题 2：单个 Text 渲染全部终端行导致主线程布局过载

**文件**: `ios-native/Alma/Agents/AgentScreen.swift`, `ios-native/Alma/Artifacts/TerminalView.swift`

**问题**：终端屏幕的渲染方式是将所有输出行合成一个大的 `Text` 视图。SwiftUI 在每次视图更新时都会重新布局整个文本。由于终端输出通常包含 50+ 行（Claude Code 屏幕），单次布局耗时约 290 ms（M5 模拟器），而 Mac 端每 280 ms 推送一帧，导致布局时间超过帧间隔，主线程永远来不及完成。此外，在命令输入框中每键入一个字符也会触发整个终端视图的重绘和布局。在 iPhone 13 Pro 等真实设备上，布局耗时会成倍增加，最终导致设备完全无响应。

```swift
// 问题代码 - TerminalGrid
struct TerminalGrid: View {
    let raw: String
    let fontSize: CGFloat
    let columns: Int

    var body: some View {
        let font = TerminalFont.current.uiFont(size: fontSize)
        Text(TerminalCells.aligned(raw, font: font))
            .font(Font(font))
            .lineLimit(nil)
            .fixedSize(horizontal: true, vertical: true)
            .frame(minWidth: CGFloat(columns) * TerminalCells.cell(font), alignment: .leading)
            .textSelection(.enabled)
    }
}
```

**修复**：将每一行拆分为独立的 `Text` 视图，并通过 `ForEach` 渲染。这样 SwiftUI 只重新布局发生变化的行，而不是整个屏幕。同时引入缓存机制，将重排后的行构建结果缓存起来，避免在每次重绘时重复计算。

```swift
// 修复代码 - TerminalGrid
struct TerminalGrid: View {
    let lines: [AttributedString]
    let fontSize: CGFloat
    let columns: Int

    var body: some View {
        let font = TerminalFont.current.uiFont(size: fontSize)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(lines.indices, id: \.self) { i in
                Text(lines[i])
                    .font(Font(font))
                    .lineLimit(1)
                    .fixedSize(horizontal: true, vertical: true)
            }
        }
        .frame(minWidth: CGFloat(columns) * TerminalCells.cell(font), alignment: .leading)
        .textSelection(.enabled)
    }

    static func lines(_ text: AttributedString) -> [AttributedString] {
        // 按换行符拆分，空行保留一个空格以占据高度
    }
}
```

此外，`AgentScreenFeed` 增加了 `styled(paneColumns:phoneColumns:font:)` 方法，使用 `RenderKey` 缓存按帧和尺寸构建的结果，避免在每次重绘时重新进行终端重排和对齐。

```swift
// 修复代码 - AgentScreenFeed 缓存
func styled(paneColumns: Int, phoneColumns: Int?, font: UIFont) -> [AttributedString] {
    let key = RenderKey(text: text, paneColumns: paneColumns, phoneColumns: phoneColumns, font: font.fontName, size: font.pointSize)
    if key == renderKey { return rendered }
    let raw = phoneColumns.map { TerminalReflow.reflow(text, paneColumns: paneColumns, to: $0) } ?? text
    rendered = TerminalGrid.lines(TerminalCells.aligned(raw, font: font))
    renderKey = key
    return rendered
}
```

调用点也相应改为先获取 `font` 并传入缓存后的行：

```swift
// 修复代码 - AgentScreenView
let font = TerminalFont.current.uiFont(size: shownSize)
if widthMode == .reflow {
    TerminalGrid(lines: feed.styled(paneColumns: columns, phoneColumns: phoneColumns, font: font), fontSize: shownSize, columns: phoneColumns)
} else {
    TerminalGrid(lines: feed.styled(paneColumns: columns, phoneColumns: nil, font: font), fontSize: shownSize, columns: columns)
}
```

### 问题 3：终端输出以小批量高频方式直接推送到主线程

**文件**: `ios-native/Alma/Artifacts/TerminalView.swift`

**问题**：`TerminalHost` 的 `handle` 方法每收到一个 `terminal_output` 数据块就立即调用 `terminal?.mirrorFeed(data)`。一个繁忙的程序（如构建、`yes` 命令、TUI 重绘）会产生大量小数据块，频繁触发视图更新和重新布局，进一步加剧主线程负担。

```swift
// 问题代码 - TerminalHost
case "terminal_output":
    if let data = json["data"]?.string, !data.isEmpty {
        terminal?.mirrorFeed(data)
    }
```

**修复**：增加输出缓冲机制。将收到的数据先累加到 `pendingOutput` 中，然后通过 `DispatchWorkItem` 在 16ms 后统一刷新一次，确保每帧最多只触发一次视图更新。同时在处理非输出类型消息前会先 `flushOutput`，保证消息顺序。

```swift
// 修复代码 - TerminalHost
private var pendingOutput = ""
private var outputFlush: DispatchWorkItem?

private func queueOutput(_ data: String) {
    pendingOutput += data
    guard outputFlush == nil else { return }
    let work = DispatchWorkItem { [weak self] in self?.flushOutput() }
    outputFlush = work
    DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(16), execute: work)
}

private func flushOutput() {
    outputFlush?.cancel()
    outputFlush = nil
    guard !pendingOutput.isEmpty else { return }
    let data = pendingOutput
    pendingOutput = ""
    terminal?.mirrorFeed(data)
}

private func handle(_ json: JSONValue, state: TerminalSessionState) {
    let type = json["type"]?.string
    if type != "terminal_output" { flushOutput() }
    switch type {
    case "terminal_output":
        if let data = json["data"]?.string, !data.isEmpty {
            queueOutput(data)
        }
        // ...
    }
}
```

同时在断开连接时取消未执行的刷新任务，避免内存泄漏或残留操作。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e31d95d9` | fix(ios): 实时终端屏幕不再冻结手机 |
| `08ce2f39` | fix(ios): 视图环境缺失图片查看器不再导致应用崩溃 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **应用崩溃** | 严重 | 在后台切换或快照时，查看图片/文件预览的用户遇到应用崩溃 |
| **设备冻结** | 严重 | 实时终端屏幕在繁忙输出或输入时导致主线程卡死，设备无响应 |
| **用户体验恶化** | 高 | 终端操作延迟极高，键入命令无反馈，持续数秒至数十秒 |
| **安全风险** | 无 | 无敏感数据或权限问题 |

## 经验教训

### 1. 环境对象必须考虑缺失场景

SwiftUI 的 `@Environment` 对象并非始终存在，尤其是在系统发起的快照、预览或后台状态下。非可选的环境属性在缺失时会导致崩溃。应当始终将可能缺失的观察对象声明为可选类型，避免隐式强依赖。

**行动项**: 审查所有 `@Environment` 非可选对象，评估在快照、后台等特殊场景下是否存在缺失风险。

### 2. 避免在 SwiftUI 视图中创建巨大的单一 Text

单个 `Text` 视图渲染大量文本时，SwiftUI 无法高效地进行增量布局，每次更新都会重新计算整个内容。对于列表或逐行更新的场景，应当将内容拆分为多个独立视图，让 SwiftUI 的 diffing 机制只更新发生变化的行。

**行动项**: 对终端、日志等滚动视图进行性能审计，禁止将大量文本绑定到单个 `Text`。

### 3. 高频异步数据应批量处理

WebSocket 或网络流中每个小数据块都直接驱动 UI 更新，会造成主线程被高频调度淹没。应当在数据源侧进行缓冲和节流，以固定帧率批量刷新 UI，既保证流畅性，也避免不必要的布局计算。

**行动项**: 建立统一的异步数据流入 UI 的批量处理规范，例如使用 `DispatchWorkItem` 或 `AsyncAlgorithms` 的节流机制。

## 预防措施

### 短期
- [ ] 对所有 `@Environment` 非可选对象进行排查，添加缺失时的降级处理或改为可选。
- [ ] 在终端视图中添加性能监控日志，确保单帧布局耗时在可控范围内。
- [ ] 增加端到端测试，模拟后台切换和快照场景，验证无崩溃。

### 长期
- [ ] 引入 SwiftUI 性能测试工具（如 Instruments 的 SwiftUI 视图调试），在 CI 中执行耗时检测。
- [ ] 对终端渲染模块进行架构优化，考虑使用 `Canvas` 或 `UIKit` 混合方案以支持超大规模输出。
- [ ] 建立 TestFlight 崩溃报告自动分析与回归测试机制，对新发现的环境缺失类崩溃快速定位。

## 相关文档

- `ios-native/Alma/Agents/AgentPaneView.swift` - 代理面板主视图，修复 Lightbox 可选性问题
- `ios-native/Alma/Artifacts/FilePreviewView.swift` - 文件/图片预览视图，修复 Lightbox 可选性问题
- `ios-native/Alma/Agents/AgentScreen.swift` - 终端屏幕渲染与缓存，修复布局过载
- `ios-native/Alma/Artifacts/TerminalView.swift` - 终端会话宿主与输出缓冲，修复高频更新