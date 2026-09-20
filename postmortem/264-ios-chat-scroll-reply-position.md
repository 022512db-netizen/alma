# Postmortem: iOS 聊天视图滚动与回复定位修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-264 |
| **严重级别** | P2 - 中等（影响体验与视觉一致性，无数据安全风险） |
| **影响范围** | 所有使用 iOS 原生端 Alma Chat 的用户；涉及短对话重开、AI 回复完成后的滚动定位、设置主题切换、主屏幕深色/Tinted 图标可读性 |
| **发生时间** | 2026-09-20 21:58 ~ 22:59 (+0800) |
| **持续时间** | 约 1 小时 1 分钟（修复提交窗口） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故由一组 iOS 原生端聊天体验缺陷组成。用户在多个场景下遇到异常：

1. **短对话重新打开时起始位置错误**：对话内容没有像普通页面一样从顶部开始，而是被底部锚点压到 composer 附近。
2. **AI 回复完成时跳动/被遮挡**：流式生成结束后，已完成的回复可能跳到 composer 或键盘下方，用户需要手动滚动才能看到最新内容。
3. **版本分页器布局突变**：多版本消息的 `VersionPager` 在生成结束时从布局中被移除并重新插入，导致周围内容上下跳动。
4. **设置主题切换不生效**：当 Settings 以 sheet 形式打开时，用户切换深色/浅色主题，sheet 本身仍保持旧主题。
5. **深色/Tinted 图标不可读**：深色与着色版图标使用细线条设计，在图标尺寸下变成黑色块，辨识度差。

该问题不涉及数据丢失或安全风险，但会影响聊天阅读顺序、操作效率和视觉一致性，因此评级为 P2。

## 时间线

按实际提交时间升序：

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-20 21:58:29 | 修复回复在回合结束后的定位、设置 sheet 主题覆盖、深色图标可读性 | `a518c826` |
| 2026-09-20 22:59:42 | 修复短对话重新打开时从顶部开始 | `e61b2502` |

## 根因分析

### 核心问题：SwiftUI 滚动布局与 presentation 层级在不同场景下缺少显式约束

这几个缺陷并非同一个全局状态问题，而是都围绕一个共同点：**聊天视图默认依赖“底部粘附”，但在短内容、流式结束、presented sheet 等场景中，单点约束或 root-level 配置并不足够。**

### 问题 1: 短对话重新打开时被底部锚点压到 composer 附近

**文件**: `ios-native/Alma/Chat/ChatView.swift`

**问题**：

聊天列表使用底部锚点进入线程。打开线程时设置 `atBottom = true` 并触发 `scrollTo("bottom", anchor: .bottom)`。当对话内容比可视区域短时，底部锚点会把整段短内容对齐到阅读区域底部，使内容看起来被 composer 顶住，而不是从顶部自然开始。修复前没有对短内容做最小高度和顶部对齐约束。

```swift
// 修复前（来自上下文）
                         .onAppear { withAnimation(Motion.snappy) { atBottom = true } }
                         .onDisappear { withAnimation(Motion.snappy) { atBottom = false } }
                     }
                     .padding(.top, 8)
                     .padding(.bottom, 8)
```

**修复**：

为内容添加最小高度，使其至少占满可视区域，并指定顶部对齐。这样即使底部锚点仍然存在，实际内容也会从阅读区域顶部开始排列。

```swift
// 修复后
                         .onAppear { withAnimation(Motion.snappy) { atBottom = true } }
                         .onDisappear { withAnimation(Motion.snappy) { atBottom = false } }
                     }
                     // A conversation shorter than the reading area starts at
                     // the top like any page, instead of being pushed down
                     // against the composer by the bottom anchor.
                     .frame(minHeight: max(0, viewport - 16), alignment: .top)
                     .padding(.top, 8)
                     .padding(.bottom, 8)
```

### 问题 2: 回复完成时布局跳动，最新回复被 composer/键盘遮挡

**文件**: `ios-native/Alma/Chat/ChatView.swift`, `ios-native/Alma/Chat/MessageRow.swift`, `ios-native/Alma/Chat/ThreadModel.swift`, `ios-native/Alma/Support/DevFlags.swift`

**问题**：

在流式生成期间，`VersionPager` 被条件移除：

```swift
// MessageRow.swift 修复前
if !generating, (message.metadata.versionCount ?? 1) > 1 {
    VersionPager(message: message)
}
```

AssistantRow 也采用相同模式。当回合结束时，`generating` 从 `true` 变为 `false`，版本分页器被重新插入布局。与此同时，回复最终渲染还会带来高亮、分页器和服务器最终快照等一系列布局变化。这些变化叠加在同一个时间点，导致内容高度突变，列表没有重新贴底，最新回复被推到 composer/键盘下方。

修复前只有 `sendTick` 用于滚动贴底，且没有针对“回合结束、最终布局落地”的沉降信号：

```swift
// ChatView.swift 修复前
.onChange(of: model.sendTick) { _, _ in
    withAnimation(Motion.settle) { proxy.scrollTo("bottom", anchor: .bottom) }
}
```

此外，headless simulator 不会显示软件键盘，导致键盘遮挡问题难以稳定复现。

**修复**：

1. **始终保留 VersionPager 的布局结构**：用 `locked` 状态降低透明度并禁用交互，而不是从布局中移除。

```swift
// MessageRow.swift 修复后
if (message.metadata.versionCount ?? 1) > 1 {
    VersionPager(message: message, locked: generating)
}

struct VersionPager: View {
    let message: ChatMessage
    var locked = false
    ...
        .opacity(locked ? 0.45 : 1)
    ...
        guard let thread, !busy, !locked else { return }
    ...
        .disabled(!enabled || busy || locked)
}
```

AssistantRow 同样修改：

```swift
// AssistantRow 修复后
if (message.metadata.versionCount ?? 1) > 1 {
    VersionPager(message: message, locked: generating).padding(.leading, -8)
}
```

2. **增加回合结束 tick**：`ThreadModel` 新增 `turnEndTick`，在流结束时递增。

```swift
// ThreadModel.swift 修复后
private(set) var turnEndTick = 0
...
isGenerating = on
if !on && reason != "reset" {
    for id in accumulators.keys { finalizeStreaming(id) }
    turnEndTick &+= 1
}
...
case "generation_completed":
    if let id = e.data["assistantMessageId"]?.string { finalizeStreaming(id) }
    turnEndTick &+= 1
```

3. **回合结束时二次贴底**：在 `turnEndTick` 变化后，如果用户原本就在底部，则在 0ms 和 250ms 两次尝试贴底，以覆盖最终布局延迟落地。

```swift
// ChatView.swift 修复后
.onChange(of: model.turnEndTick) { _, _ in
    guard atBottom else { return }
    Task { @MainActor in
        for delay in [0, 250] {
            try? await Task.sleep(for: .milliseconds(delay))
            withAnimation(Motion.settle) { proxy.scrollTo("bottom", anchor: .bottom) }
        }
    }
}
```

4. **增加开发期键盘 inset 模拟**：在 headless simulator 中可以用 `ALMA_DEV_KEYBOARD_INSET` 模拟键盘高度。

```swift
// ChatView.swift 修复后
.safeAreaInset(edge: .bottom, spacing: 0) {
    if DevFlags.keyboardInset > 0 { Color.clear.frame(height: DevFlags.keyboardInset) }
}
```

```swift
// DevFlags.swift 修复后
nonisolated(unsafe) static let keyboardInset =
    Double(ProcessInfo.processInfo.environment["ALMA_DEV_KEYBOARD_INSET"] ?? "") ?? 0
```

### 问题 3: 主题切换无法覆盖已打开的 Settings sheet

**文件**: `ios-native/Alma/App/AlmaApp.swift`, `ios-native/Alma/Settings/SettingsView.swift`

**问题**：

SwiftUI 的 `.preferredColorScheme` 放在根视图上，只会影响根视图自己的 presentation。Settings 本身通常以 sheet 形式打开，属于独立 presentation。当用户在 Settings sheet 中切换主题时，根视图的 `preferredColorScheme` 无法传递到已经 presented 的 sheet，导致 sheet 保持旧主题，而外围窗口已经变为新主题。

```swift
// AlmaApp.swift 修复前
RootView()
    .environment(app)
    .preferredColorScheme(appearance == "light" ? .light : appearance == "dark" ? .dark : nil)
    .onOpenURL { url in ... }
```

**修复**：

新增统一 `Appearance` 工具，从 UIKit 层遍历 `UIWindowScene`、`UIWindow` 和所有 presented view controllers，显式设置 `overrideUserInterfaceStyle`。同时 Settings sheet 自身声明 `.preferredColorScheme`，避免被 presentation 固定旧 scheme。

```swift
// AlmaApp.swift 修复后
RootView()
    .environment(app)
    .preferredColorScheme(Appearance.scheme(appearance))
    .onAppear { Appearance.apply(appearance) }
    .onChange(of: appearance) { _, raw in Appearance.apply(raw) }
    .onOpenURL { url in ... }

enum Appearance {
    static func scheme(_ raw: String) -> ColorScheme? {
        switch raw {
        case "light": .light
        case "dark": .dark
        default: nil
        }
    }

    @MainActor static func apply(_ raw: String) {
        let style: UIUserInterfaceStyle = switch raw {
        case "light": .light
        case "dark": .dark
        default: .unspecified
        }
        for scene in UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }) {
            for window in scene.windows {
                if window.overrideUserInterfaceStyle != style {
                    window.overrideUserInterfaceStyle = style
                }
                var vc = window.rootViewController
                while let v = vc {
                    if v.overrideUserInterfaceStyle != style {
                        v.overrideUserInterfaceStyle = style
                    }
                    vc = v.presentedViewController
                }
            }
        }
    }
}
```

```swift
// SettingsView.swift 修复后
.presentationDetents([.large])
.preferredColorScheme(Appearance.scheme(appearance))
```

### 问题 4: 深色/Tinted 图标在图标尺寸下不可读

**文件**: 
- `ios-native/Alma/Resources/Assets.xcassets/AppIcon-Display.imageset/icon-dark.png`
- `ios-native/Alma/Resources/Assets.xcassets/AppIcon.appiconset/AppIcon-dark.png`
- `ios-native/Alma/Resources/Assets.xcassets/AppIcon.appiconset/AppIcon-tinted.png`

**问题**：

深色和着色版图标使用细线条设计，在大尺寸下尚可，但缩小到主屏幕图标尺寸后线条收缩，视觉上糊成黑色块，失去辨识度。

**修复**：

将深色和着色版图标替换为填充式肖像设计，使其在图标尺寸下仍可读。这是纯资源替换，不涉及逻辑代码。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `a518c826` | fix(ios-native): 修复回复在回合结束后的定位；让 theme switch 覆盖已打开的 sheet；替换深色图标为可读版本 |
| `e61b2502` | fix(ios-native): 修复短对话重新打开时从顶部开始显示 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **阅读起始位置错误** | 中 | 短对话重新打开时内容被推至 composer 附近，用户从底部而非顶部开始阅读 |
| **最新回复被遮挡/跳动** | 高 | AI 生成结束时，最新回复可能跳到 composer/键盘下方；用户必须手动滚动才能看到结尾 |
| **布局不稳定** | 中 | `VersionPager` 在生成结束时被移除并重新插入，多版本消息周围内容会上下跳动 |
|