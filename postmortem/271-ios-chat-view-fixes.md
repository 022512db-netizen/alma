# Postmortem: iOS 聊天界面修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-271 |
| **严重级别** | P2 - 中等 (界面稳定性与交互问题) |
| **影响范围** | 运行 iOS 27 的 Alma iOS 客户端用户，特别是聊天视图中存在多轮消息、键盘弹出以及最后一条回复带有可选择 Markdown 的场景 |
| **发生时间** | 2026-09-25 (发现与修复) |
| **持续时间** | 约 48 分钟 (10:38 ~ 11:26) |
| **修复 Commits** | 2 个 |

## 事故描述

在 iOS 27 系统中，Alma 聊天界面出现了两个独立但相关的用户体验问题：

1. **消息重叠**：当用户在多轮对话中弹出键盘、且消息行发生重新测量时，最新一条 AI 回复会绘制在它前一条消息之上，造成视觉重叠。用户报告称“再次出现重叠”，且截图显示键盘处于弹出状态时尤为明显。
2. **对话意外跳转**：当用户在对话区域任意位置点击时，即使没有键盘弹出，应用也会无条件发送 `resignFirstResponder`。在 iOS 27 上，如果最后一条回复以可选择的 Markdown 结尾，这一操作会导致对话整体滚动跳转，用户描述为“点屏幕的任何位置都会飞”。

这两个问题均发生在 iOS 27 上，影响依赖 iOS 原生聊天视图的用户。虽然不涉及数据丢失或安全风险，但严重破坏了聊天的阅读连续性和交互稳定性，属于 P2 级别的界面缺陷。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-25 10:38:27 | 修复键盘无条件收起导致的对话跳转 | `513a5523` |
| 2026-09-25 11:26:13 | 修复最新回复与上一条消息重叠 | `0540b9bd` |

## 根因分析

### 问题 1: LazyVStack 与普通 Stack 混用导致最新消息重叠

**文件**: `ios-native/Alma/Chat/ChatView.swift`

**问题**：聊天视图原本使用一个外层 `VStack` 将“历史消息”和“最新消息”分开布局：历史消息放在 `LazyVStack` 中，而最新消息（以及底部标记）放在该 `LazyVStack` 之后的普通 `ZStack` 中。`ZStack` 的位置依赖于 `LazyVStack` 报告的高度。在 iOS 27 上，当键盘弹出导致页面尺寸变化、消息行重新测量时，`LazyVStack` 报告的高度会滞后于其内部行实际绘制的位置。因此，后续的普通 `ZStack` 会以过时的高度为基准进行布局，最终把最新消息绘制在前一条消息之上，造成重叠。

```swift
// 问题代码（简化）
VStack(alignment: .leading, spacing: Theme.Spacing.messageGap) {
    if !head.isEmpty {
        LazyVStack(alignment: .leading, spacing: Theme.Spacing.messageGap) {
            ForEach(head) { m in
                MessageRow(message: m, isLast: false, generating: model.isGenerating)
                    .id(m.id)
            }
        }
    }
    ZStack(alignment: .top) {
        // 最新消息的 hold 与 tail 内容
    }
    Color.clear.frame(height: 1).id("bottom")
}
```

**修复**：将所有消息行（包括历史消息、最新消息以及底部标记）统一放入同一个 `LazyVStack` 中。由于同一个 `LazyVStack` 负责所有行的布局，行与行之间不可能发生重叠。同时保留容器相对帧的底部锚定策略，确保新线程在空白状态下仍能正确显示。

```swift
// 修复代码（简化）
LazyVStack(alignment: .leading, spacing: Theme.Spacing.messageGap) {
    ForEach(head) { m in
        MessageRow(message: m, isLast: false, generating: model.isGenerating)
            .id(m.id)
    }
    ZStack(alignment: .top) {
        // 最新消息的 hold 与 tail 内容
    }
    Color.clear.frame(height: 1).id("bottom")
}
```

### 问题 2: 无条件收起键盘导致对话意外跳转

**文件**: `ios-native/Alma/Chat/ChatView.swift`, `ios-native/Alma/App/AlmaApp.swift`

**问题**：对话区域上的任意点击都会调用 `hideKeyboard()`，该函数无条件执行 `UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), ...)`。即使键盘没有弹出，也会发送 `resignFirstResponder`。在 iOS 27 上，当最后一条回复以可选择的 Markdown 结尾时，这会导致对话滚动视图跳转到某个接管焦点的位置，用户感知为“点屏幕的任何位置都会飞”。

```swift
// 问题代码
@MainActor
func hideKeyboard() {
    UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
}
```

**修复**：引入 `KeyboardPresence` 类，通过系统键盘的 `keyboardWillShowNotification` 和 `keyboardWillHideNotification` 通知跟踪键盘的可见状态。在应用启动时即开始观察，确保状态始终准确。`hideKeyboard()` 现在只在键盘确实可见时才发送 `resignFirstResponder`，从而避免无键盘时的不必要操作。

```swift
// 修复代码
/// 跟踪系统键盘是否在屏幕上，由系统通知驱动。
@MainActor
final class KeyboardPresence {
    static let shared = KeyboardPresence()
    private(set) var visible = false
    private var tokens: [NSObjectProtocol] = []

    func start() {
        guard tokens.isEmpty else { return }
        let center = NotificationCenter.default
        tokens.append(center.addObserver(forName: UIResponder.keyboardWillShowNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { KeyboardPresence.shared.visible = true }
        })
        tokens.append(center.addObserver(forName: UIResponder.keyboardWillHideNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { KeyboardPresence.shared.visible = false }
        })
    }
}

@MainActor
func hideKeyboard() {
    KeyboardPresence.shared.start()
    guard KeyboardPresence.shared.visible else { return }
    UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
}
```

同时在 `AlmaApp.swift` 的初始化中启动键盘观察：

```swift
// 在 App 初始化时
// Observe the keyboard before anything can raise it, so hideKeyboard() knows.
KeyboardPresence.shared.start()
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `513a5523` | fix(ios): a tap only dismisses the keyboard when one is showing |
| `0540b9bd` | fix(ios): the newest reply is no longer drawn over the one before it |

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 聊天布局架构设计 | 在垂直布局中混用 `LazyVStack` 与普通 `ZStack`，依赖惰性容器的高度报告进行定位 |
| 键盘收起逻辑 | 无条件发送 `resignFirstResponder`，未区分键盘是否可见 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉重叠** | 中 | 最新 AI 回复覆盖前一条消息，用户无法阅读完整内容 |
| **交互跳转** | 中 | 对话区域任意点击导致滚动位置意外跳转，打断阅读与操作 |
| **选择性触发** | 低 | 重叠问题主要出现在键盘弹出且消息行重新测量的场景；跳转问题主要出现在最后一条回复含可选择 Markdown 时 |
| **平台相关性** | 中 | 仅在 iOS 27 上复现，iOS 26.5 及以下未观察到 |

## 复现步骤

1. 在 iOS 27 设备上打开 Alma 应用。
2. 进入一个包含多轮消息的聊天线程。
3. 弹出键盘，观察最新一条 AI 回复是否与前一条消息重叠。
4. 关闭键盘，点击对话区域任意位置，若最后一条回复包含可选择 Markdown，观察对话是否突然跳转。
5. 重复步骤 3-4，可稳定复现两个问题。

## 经验教训

### 1. 避免在垂直布局中混用惰性容器与普通容器

当需要按顺序显示一系列行时，应使用同一个布局容器（如 `LazyVStack`）统一管理所有行，而不是将惰性容器与普通容器混合排列。惰性容器的布局信息可能滞后于实际渲染，导致后续普通容器使用陈旧的高度进行定位，引发重叠或错位。

**行动项**: 审查所有聊天界面中的布局容器使用，确保消息行由单一容器统一布局，禁止将 `LazyVStack` 与普通 `ZStack` 混排在同一垂直流中。

### 2. 状态驱动的 UI 操作必须依赖真实状态

键盘收起操作不应无条件执行，而应首先检查键盘是否确实可见。通过系统通知维护键盘状态，并在操作前进行判断，可以避免无意义的 `resignFirstResponder` 调用，进而避免 iOS 27 上的意外跳转。

**行动项**: 为所有类似的 UI 系统操作（如键盘、焦点、滚动）建立状态跟踪机制，确保操作基于真实状态执行。

### 3. 平台升级后的回归测试

iOS 27 引入了新的布局和焦点行为，导致原本在旧版本上正常的代码出现重叠和跳转。应在主要系统版本升级后，针对原生聊天视图进行专项回归测试，重点关注键盘交互、多消息布局和 Markdown 渲染场景。

**行动项**: 制定 iOS 大版本升级后的回归测试清单，覆盖聊天视图的键盘弹出/收起、消息滚动、多轮对话和富文本渲染。

## 预防措施

### 短期

- [ ] 在 iOS 27 模拟器与真机上运行聊天界面自动化测试，覆盖键盘弹出、多消息滚动和 Markdown 内容选择场景。
- [ ] 审查 `ChatView.swift` 中其他可能依赖惰性容器高度报告进行定位的代码段。
- [ ] 为 `KeyboardPresence` 添加单元测试，验证通知触发后状态切换正确。

### 长期

- [ ] 重构聊天视图布局，使用 SwiftUI 原生的 `ScrollView` + `LazyVStack` 单一容器模式，避免嵌套容器导致的测量滞后。
- [ ] 建立统一的键盘状态管理模块，供所有视图共享，避免重复实现。
- [ ] 引入 iOS 27 及后续版本的 CI 真机测试流水线，提前发现平台差异问题。

## 相关文档

- `ios-native/Alma/Chat/ChatView.swift` - 聊天视图主要布局与键盘处理逻辑修改
- `ios-native/Alma/App/AlmaApp.swift` - 应用启动时初始化键盘状态观察