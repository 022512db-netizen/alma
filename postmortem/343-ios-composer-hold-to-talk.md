# Postmortem: iOS 输入框长按说话交互修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-343 |
| **严重级别** | P2 - 中等（功能可用性受限与视觉反馈混淆） |
| **影响范围** | iOS 原生端使用“长按说话”功能的用户，尤其是键盘已弹出或输入框中已有文字时 |
| **发生时间** | 2026-11-06 21:52:47 +0800 ~ 2026-11-06 22:22:54 +0800 |
| **持续时间** | 约 30 分钟（首次修复提交与最终修复提交间隔） |
| **修复 Commits** | 2 个 |

## 事故描述

iOS 原生端的“长按输入框说话”功能在键盘弹出或输入框已有文字时无法触发。此前，长按手势只在输入框未聚焦的“静止状态”下可用；一旦输入框获得焦点、键盘弹出，长按会被系统文本编辑手势占用，用于光标定位、选择和粘贴。用户如果希望继续使用语音输入，必须先收起键盘或清空输入框，操作路径明显中断。

除此之外，按住说话卡片与输入框在视觉上被割裂：按住时输入框单独变为按压色，上滑取消时整个面板被压暗，用户容易误以为整个组件进入了取消或失败状态。录音状态也缺少直观的“麦克风已打开”指示，转写文字的可读性不佳。这些问题共同导致 iOS 端长按说话功能的可用性和清晰度下降。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-06 21:52:47 | 首次修复：为已聚焦输入框增加窗口级长按手势，恢复键盘弹出/已有文字场景下的长按说话 | `cb1a5c3f` |
| 2026-11-06 22:22:54 | 二次修复：统一按住说话卡片与输入框为一整块玻璃面板，优化状态提示与呼吸圆点 | `28ea08c1` |

## 根因分析

### 问题 1: 长按说话与文本编辑手势冲突，键盘弹出后无法触发

**文件**: `ios-native/Alma/Chat/ComposerView.swift`、`ios-native/Alma/Chat/HoldToTalk.swift`

**问题**：原 `holdZone` 计算属性要求 `!focused` 才允许按住说话。输入框一旦成为 first responder（键盘弹出），`focused` 为 `true`，`holdZone` 直接返回 `false`。此时长按被系统文本选择、光标移动和放大镜等手势占用，没有为语音输入提供任何替代路径。

同时，原来的视图分支在 `hold != nil` 时先渲染 `HoldToTalkStrip`，输入框本身会被移除。即使尝试从已聚焦输入框启动 hold，输入框视图也会立即消失，触摸序列可能被破坏。

```swift
// 问题代码 - ComposerView.swift
private var holdZone: Bool {
    if hold != nil { return true }
    return !focused && !voiceOver && model.editing == nil && !tapDictating && !(model.isGenerating && !personalChat)
}
```

**修复**：将按住说话的能力抽成 `holdAvailable`，并将按住来源区分为静止输入框区域（`holdZone`）和已聚焦输入框长按（`focusedHold`）。

```swift
// 修复代码 - ComposerView.swift
/// Holding the field talks in any state, keyboard up or not, typed
/// words or not (as in WeChat); not for VoiceOver, an edit, a tapped
/// dictation, or while a reply runs that a send would not steer.
private var holdAvailable: Bool {
    !voiceOver && model.editing == nil && !tapDictating && !(model.isGenerating && !personalChat)
}

/// The focused field's hold (`FocusedFieldHold`): on while the keyboard
/// is up, and through the hold it started.
private var focusedHold: Bool {
    if hold != nil { return !holdByZone }
    return focused && holdAvailable
}
```

为已聚焦输入框增加 `FocusedFieldHold`，它是一个 `UIViewRepresentable`，将 `UILongPressGestureRecognizer` 挂载到 `UIWindow` 上。该识别器只接受位于输入框锚点范围内的触摸，并且允许与系统文本编辑手势同时识别，从而在不干扰快速点击、拖动选择和放大镜的前提下，识别长按说话。

```swift
// 修复代码 - HoldToTalk.swift
struct FocusedFieldHold: UIViewRepresentable {
    var enabled: Bool
    let onBegan: () -> Void
    let onMove: (_ cancelArmed: Bool) -> Void
    let onEnded: (_ outcome: HoldToTalk.Outcome) -> Void
    let onCancelled: () -> Void

    func makeUIView(context: Context) -> Anchor {
        let v = Anchor()
        v.isUserInteractionEnabled = false
        v.coordinator = context.coordinator
        context.coordinator.anchor = v
        return v
    }

    @MainActor final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        lazy var recognizer: UILongPressGestureRecognizer = {
            let r = UILongPressGestureRecognizer(target: self, action: #selector(handle(_:)))
            r.minimumPressDuration = HoldToTalk.focusedHoldAfter
            r.allowableMovement = 10
            r.delaysTouchesBegan = false
            r.delaysTouchesEnded = false
            r.isEnabled = false
            r.delegate = self
            return r
        }()

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { true }
    }
}
```

开始 hold 时，通过 `focused = false` 收起键盘，并记录本次按住来自哪一个来源（`holdByZone`）。这样同一按住过程中的触摸所有权保持不变。

```swift
// 修复代码 - ComposerView.swift
private func beginHold(byZone: Bool) {
    Haptics.impact(.medium)
    holdByZone = byZone
    // As in WeChat, the keyboard goes away for the recording.
    focused = false
    holdNoteTask?.cancel()
    holdNote = nil
    holdCancelArmed = false
    // ...
}
```

### 问题 2: 按住说话卡片与输入框视觉割裂，取消状态反馈错误

**文件**: `ios-native/Alma/Chat/ComposerView.swift`

**问题**：原实现叠加了两个背景。第一个背景在录音且未进入取消区域时，给输入框单独加上 `Theme.Personal.ink` 的 0.05 透明度按压色；第二个背景在进入取消区域时，给整个 `RoundedRectangle` 叠加 `Color.black.opacity(0.14)`。这造成两个问题：

1. 输入框单独变色，使卡片和输入框看起来像两个分离组件，而不是一整块玻璃。
2. 上滑取消时整个面板变暗，用户会被误导为整个组件进入取消或危险状态，而实际上只有滑动取消这个局部区域应当强调。

```swift
// 问题代码 - ComposerView.swift
.background {
    // Held: the field turns pressed, as in WeChat.
    UnevenRoundedRectangle(topLeadingRadius: holdLift > 0 ? 0 : 26, bottomLeadingRadius: 26,
                           bottomTrailingRadius: 26, topTrailingRadius: holdLift > 0 ? 0 : 26, style: .continuous)
        .fill(Theme.Personal.ink)
        .opacity(hold == .recording && !holdCancelArmed ? 0.05 : 0)
}
.background {
    // One glass for the field and, while held, the card above:
    // it grows up from the field's top edge without moving the
    // field or the list.
    Color.clear
        .personalGlass(RoundedRectangle(cornerRadius: 26, style: .continuous))
        .overlay {
            // Slid up to cancel: the whole panel dims.
            RoundedRectangle(cornerRadius: 26, style: .continuous)
                .fill(Color.black.opacity(holdCancelArmed && hold == .recording ? 0.14 : 0))
        }
        .padding(.top, -holdLift)
        .allowsHitTesting(false)
}
```

**修复**：删除第一个按压色背景和第二个全局压暗 overlay，只保留一个 `personalGlass` 背景。卡片与输入框共同使用一整块玻璃面板，唯一的接缝是它们之间的发丝线。取消状态不再使整块面板变暗，只有取消区域本身的视觉和触觉反馈保留。

```swift
// 修复代码 - ComposerView.swift
.background {
    // One glass for the field and, while held, the card above:
    // it grows up from the field's top edge without moving the
    // field or the list. Nothing tints the field's part of it
    // (nor the whole, slid up to cancel): card and field read as
    // one continuous pane, the hairline the only seam.
    Color.clear
        .personalGlass(RoundedRectangle(cornerRadius: 26, style: .continuous))
        .padding(.top, -holdLift)
        .allowsHitTesting(false)
}
```

### 问题 3: 语音状态提示不直观，麦克风开启无明确视觉反馈

**文件**: `ios-native/Alma/Chat/HoldToTalk.swift`

**问题**：原状态行只有文本和“上滑 取消”提示，没有视觉指示器表明麦克风正在收音。提示文字使用 `Theme.Personal.muted.opacity(0.7)`，对比度较低；三行转写文字中最旧一行从 `black.opacity(0.15)` 开始渐变，导致顶部仍有半透明残留，削弱了淡出效果，影响阅读。

```swift
// 问题代码 - HoldToTalk.swift
VStack(alignment: .leading, spacing: 8) {
    HStack(spacing: 12) {
        Text(status)
            .foregroundStyle(cancelArmed ? Theme.Personal.ink : Theme.Personal.muted)
            .contentTransition(.opacity)
        Spacer(minLength: 0)
        if !sending && !cancelArmed {
            Text(HoldToTalkWords.slideToCancel)
                .foregroundStyle(Theme.Personal.muted.opacity(0.7))
                .transition(.opacity)
        }
    }
    // ...
    LinearGradient(stops: [.init(color: .black.opacity(0.15), location: 0), .init(color: .black, location: 0.34)],
                   startPoint: .top, endPoint: .bottom)
}
```

**修复**：新增 `ListeningDot` 视图，在麦克风打开时显示一个 6pt 的呼吸圆点，动画在 1.1 秒内 0.35↔1 透明度循环。发送中或识别失败时隐藏；在取消区域时保持静止并使用 `muted` 颜色；在系统“降低动态效果”开启时保持静止。状态行采用 `firstTextBaseline` 对齐，间距从 8pt 收紧到 6pt，底部间距从 12pt 收紧到 10pt。渐变遮罩从 `.clear` 开始，到 0.5 处完全变黑，使最旧一行完全淡出。

```swift
// 修复代码 - HoldToTalk.swift
VStack(alignment: .leading, spacing: 6) {
    HStack(alignment: .firstTextBaseline, spacing: 12) {
        HStack(spacing: 6) {
            if showsDot {
                ListeningDot(tint: cancelArmed ? Theme.Personal.muted : Theme.accent, breathing: !cancelArmed)
                    .transition(.opacity)
            }
            Text(status)
                .foregroundStyle(cancelArmed ? Theme.Personal.ink : Theme.Personal.muted)
                .contentTransition(.opacity)
        }
        Spacer(minLength: 0)
        if !sending && !cancelArmed {
            Text(HoldToTalkWords.slideToCancel)
                .foregroundStyle(Theme.Personal.muted)
                .transition(.opacity)
        }
    }
    // ...
    LinearGradient(stops: [.init(color: .clear, location: 0), .init(color: .black, location: 0.5)],
                   startPoint: .top, endPoint: .bottom)
}

/// The microphone is open: not finishing, not failed.
private var showsDot: Bool {
    if sending { return false }
    if case .failed = dictation.state { return false }
    return true
}
```

`ListeningDot` 通过 `accessibilityReduceMotion` 环境值支持降低动态效果：开启后不再呼吸，保持全透明度静止显示。

```swift
// 修复代码 - HoldToTalk.swift
private struct ListeningDot: View {
    let tint: Color
    let breathing: Bool
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var dim = false

    var body: some View {
        Circle()
            .fill(tint)
            .frame(width: 6, height: 6)
            .opacity(!reduceMotion && dim ? 0.35 : 1)
            .animation(breathing && !reduceMotion ? .easeInOut(duration: 1.1).repeatForever(autoreverses: true) : .default, value: dim)
            .onAppear { dim = breathing }
            .onChange(of: breathing) { _, now in dim = now }
            .accessibilityHidden(true)
    }
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `cb1a5c3f` | fix(ios): long-press the composer to talk with the keyboard up or text typed |
| `28ea08c1` | fix(ios): hold-to-talk card and field read as one pane of glass (#472) |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能缺失** | 高 | 键盘弹出或输入框已有文字时无法长按说话，需要先收起键盘或清空文字 |
| **交互误解** | 中 | 上滑取消时整个面板变暗，用户误以为整体进入取消/危险状态 |
| **状态反馈不足** | 中 | 麦克风开启时无明确视觉指示，只能通过文字状态判断是否正在收音 |
| **可读性下降** | 低 | 三行转写文字中最旧一行半透明残留，影响阅读和视觉层次 |
| **视觉一致性** | 低 | 按住时输入框单独变色，卡片与输入框看起来不是同一块玻璃面板 |

## 经验教训

### 1. 手势冲突需要分层处理，而不是二选一

在 SwiftUI 中，任何覆盖在 first responder 输入框上的手势视图都可能拦截系统文本编辑手势。早先的“要么编辑、要么说话”设计造成了功能缺口。正确做法是使用窗口级 `UILongPressGestureRecognizer`，设置 `shouldRecognizeSimultaneouslyWith` 允许与系统手势共存，只在长按阈值达到后接管，快速点击和拖动仍交还系统。

**行动项**: 建立 iOS 手势处理规范，凡涉及 first responder 区域的新增手势，必须评估 `delaysTouchesBegan/Ended`、`allowableMovement` 和 simultaneous 识别策略。

### 2. 视觉反馈应精确映射到交互状态，而不是全局变化

滑到取消时整个面板变暗，是典型的过度反馈。用户无法区分“取消区域”和“整体面板状态”的变化。取消状态应只强调取消动作本身，而不是让整张卡片看起来失败或危险。同理，输入框单独变色会破坏卡片与输入框的整体感。

**行动项**: 对交互状态视觉反馈做组件级审查，确保每个状态变化只影响相关区域，避免全局叠加。

### 3. 动态指示器必须有可访问性降级路径

新增呼吸圆点不仅提升了状态可见性，还通过 `accessibilityReduceMotion` 支持了“降低动态效果”。动态 UI 元素在设计时必须同步考虑 `Reduce Motion` 和 VoiceOver，否则会对部分用户造成干扰或不可用。

**行动项**: 新增动态指示器时必须包含 `accessibilityReduceMotion` 降级和 `accessibilityHidden` 决策，并在 VoiceOver 下验证可达性。

## 预防措施

### 短期

- [ ] 回归测试 iOS 长按说话在“键盘弹出”“已输入文字”“空字段”三种状态下的表现
- [ ] 测试上滑取消、松开发送、快速点击和拖动选择文本等手势冲突场景
- [ ] 检查 VoiceOver 下长按说话的可达性，确保字段隐藏时无障碍标签正确

### 长期

- [ ] 将 `FocusedFieldHold` 手势管理抽象为可复用组件，支持其他 first responder 输入场景
- [ ] 建立交互状态反馈规范，区分局部/全局反馈，避免误导用户
- [ ] 增加 UI 自动化测试覆盖按住说话卡片状态，包括 Reduce Motion 下的呼吸动画降级

## 相关文档

- `ios-native/Alma/Chat/ComposerView.swift` - 输入框主视图：`holdZone`、`focusedHold` 状态，玻璃面板背景，`FocusedFieldHold` 嵌入，`beginHold` 状态管理
- `ios-native/Alma/Chat/HoldToTalk.swift` - 长按说话卡片与手势：`FocusedFieldHold` 窗口级手势，`ListeningDot`，状态变化与渐变遮罩