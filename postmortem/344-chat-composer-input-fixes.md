# Postmortem: 聊天输入区交互修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-344 |
| **严重级别** | P2 - 一般（交互体验问题） |
| **影响范围** | iOS 原生 Alma 聊天输入区；所有使用“按住说话”功能的用户，以及 iOS 26.1+ 个人聊天中底部输入条用户 |
| **发生时间** | 2026-11-07（修复提交时间） |
| **持续时间** | 约 21 分钟（首个修复提交到最终修复提交） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故主要涉及聊天输入区的两类用户可见问题：

1. **按住说话交互不符合预期**  
   原始实现中，用户按住说话并松手后，语音识别结果不会直接发送，而是先填入输入框并自动弹起键盘，要求用户再次确认或编辑后手动发送。这与微信“松开发送”的交互心智不一致，增加了不必要的操作步骤，并可能导致用户以为消息已发送、实际仍停留在草稿状态。

2. **底部输入条视觉与焦点状态问题**  
   在 iOS 26.1+ 上，聊天页底部输入条未采用系统 `safeAreaBar`，而是使用自定义 `safeAreaInset` + `BottomPageFade` 实现底部淡出效果，导致底部淡出与顶部系统边缘效果渲染不一致。更严重的是，移动到 `safeAreaBar` 后，SwiftUI 的 `@FocusState` 在 bar 内不会变为 `true`，原有的按住说话手势门控依赖 `focused` 状态，导致输入中与静止状态的判定错误，可能让正在输入的输入框被误判为静止输入框而走错手势路径。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-07 | fix(ios): hold to talk sends on release, as in WeChat — no edit step | `1722e459` |
| 2026-11-07 | fix(ios): bottom fade is the system scroll edge effect, same as the top | `8a4fedf4` |

## 根因分析

### 问题 1: 按住说话释放后进入编辑态而非直接发送

**文件**: `ios-native/Alma/Chat/HoldToTalk.swift`、`ios-native/Alma/Chat/ComposerView.swift`

**问题**：  
按住说话状态机的释放结果为 `.fill`，语义是“松手后填入输入框进行编辑”，而不是“松手后直接发送”。这个交互设计与微信的按住说话逻辑不一致。同时，`minimumHold` 设置为 1 秒，过短的按住时间会触发“说话时间太短”提示；未识别到内容时也会弹出“没有听清”提示。这些额外的提示和编辑步骤中断了用户操作流。

```swift
// 问题代码 - HoldToTalk.swift
static let minimumHold: TimeInterval = 1

enum Outcome: Equatable {
    /// Let go before the hold began: an ordinary tap.
    case tap
    /// Held, but too briefly to be meant.
    case tooShort
    /// Let go in the cancel zone.
    case cancel
    /// Let go: the words go into the field to edit.
    case fill
}

static func outcome(holding: Bool, heldFor: TimeInterval, translation: CGSize) -> Outcome {
    guard holding else { return .tap }
    if inCancelZone(translation) { return .cancel }
    if heldFor < minimumHold { return .tooShort }
    return .fill
}
```

```swift
// 问题代码 - ComposerView.swift
case .tap, .fill:
    hold = .sending
    Task {
        let words = await dictation.finish()
        guard hold == .sending else { return }
        hold = nil
        guard !words.isEmpty else {
            note(HoldToTalkWords.nothing)
            return
        }
        // Words typed before the hold go with what was said.
        // They land in the field, keyboard up, to correct before
        // sending, as in WeChat.
        let typed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        text = typed.isEmpty ? words : text + (text.last?.isWhitespace == true ? "" : " ") + words
        heldWords = true
        Haptics.selection()
        focused = true
    }
case .tooShort:
    Haptics.notify(.warning)
    dictation.cancel()
    hold = nil
    note(HoldToTalkWords.tooShort)
```

**修复**：  
将释放结果改为 `.send`，松手后直接调用 `sendSpoken()` 发送。移除 `heldWords` 编辑状态，未识别内容时静默返回，不再弹出提示；最短有效按住时间从 1 秒降低到 0.5 秒，过短按住被视为滑动而非警告。

```swift
// 修复代码 - HoldToTalk.swift
static let minimumHold: TimeInterval = 0.5

enum Outcome: Equatable {
    /// Let go before the hold began: an ordinary tap.
    case tap
    /// Held, but too briefly to be meant: nothing happens.
    case tooShort
    /// Let go in the cancel zone.
    case cancel
    /// Let go: the words are sent.
    case send
}

static func outcome(holding: Bool, heldFor: TimeInterval, translation: CGSize) -> Outcome {
    guard holding else { return .tap }
    if inCancelZone(translation) { return .cancel }
    if heldFor < minimumHold { return .tooShort }
    return .send
}
```

```swift
// 修复代码 - ComposerView.swift
case .tap, .send:
    // Let go: the words are sent, as in WeChat. Nothing heard,
    // nothing sent; the composer just settles back.
    hold = .sending
    Task {
        let words = await dictation.finish()
        guard hold == .sending else { return }
        hold = nil
        guard !words.isEmpty else { return }
        // Words typed before the hold go with what was said.
        let typed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        text = typed.isEmpty ? words : text + (text.last?.isWhitespace == true ? "" : " ") + words
        sendSpoken()
    }
case .tooShort:
    // A slip: nothing happens.
    dictation.cancel()
    hold = nil
```

---

### 问题 2: 底部淡出使用自定义 `safeAreaInset` 而非系统 `safeAreaBar`

**文件**: `ios-native/Alma/Design/Motion.swift`

**问题**：  
`bottomBand` 在实现底部输入条时统一使用 `safeAreaInset`，并在 band 顶部叠加自定义 `BottomPageFade` 或 `BottomEdgeFade`。在 iOS 26.1+ 上，系统已经支持 `safeAreaBar`，并且系统滚动边缘效果可以与顶部 bar 使用同一渲染器。自定义淡出效果在视觉上与顶部系统边缘效果不一致，也可能出现材质 tint 读取为平面灰色块等问题。

```swift
// 问题代码 - Motion.swift
func bottomBand<Band: View>(page: Color? = nil, @ViewBuilder _ band: () -> Band) -> some View {
    safeAreaInset(edge: .bottom, spacing: 0) {
        band().background(alignment: .top) {
            if let page { BottomPageFade(page: page) } else { BottomEdgeFade() }
        }
    }
}
```

**修复**：  
将 `bottomBand` 改为 `BottomBand` modifier，在 iOS 26.1+ 且提供 `page` 颜色时使用 `safeAreaBar`，让系统绘制滚动边缘效果；在更早版本上继续使用 `safeAreaInset` + `BottomPageFade` 作为 fallback。

```swift
// 修复代码 - Motion.swift
func bottomBand<Band: View>(page: Color? = nil, @ViewBuilder _ band: () -> Band) -> some View {
    modifier(BottomBand(page: page, band: band()))
}

private struct BottomBand<Band: View>: ViewModifier {
    let page: Color?
    let band: Band

    // AnyView and 26.1 for the reason FloatingChrome gives.
    func body(content: Content) -> AnyView {
        if #available(iOS 26.1, *), page != nil {
            return AnyView(content.safeAreaBar(edge: .bottom, spacing: 0) { band })
        }
        return AnyView(content.safeAreaInset(edge: .bottom, spacing: 0) {
            band.background(alignment: .top) {
                if let page { BottomPageFade(page: page) } else { BottomEdgeFade() }
            }
        })
    }
}
```

---

### 问题 3: `safeAreaBar` 内 `@FocusState` 失效导致按住说话门控错误

**文件**: `ios-native/Alma/Chat/ComposerView.swift`

**问题**：  
在 iOS 26.1+ 使用 `safeAreaBar` 承载 composer 后，SwiftUI 的 `@FocusState` 在 bar 内不会变为 `true`。原有 `holdZone` 和 `focusedHold` 都依赖 `focused` 来判断输入框是否正在编辑：

```swift
// 问题代码 - ComposerView.swift
@FocusState private var focused: Bool

private var holdZone: Bool {
    if hold != nil { return holdByZone }
    return !focused && holdAvailable
}

private var focusedHold: Bool {
    if hold != nil { return !holdByZone }
    return focused && holdAvailable
}

.onChange(of: focused) { _, now in
    if !now, Date() < holdFocusUntil { focused = true }
}
.onChange(of: focused) { _, now in model.composerFocused = now }
```

当 `focused` 始终为 `false` 时，正在编辑中的输入框会被误判为未聚焦状态，导致 `holdZone` 错误地保持为 `true`，而 `focusedHold` 错误地保持为 `false`。用户正在打字或键盘弹出时，按住手势可能走上“静止输入框上的按住说话”路径，而不是“聚焦输入框上的长按说话”路径，造成交互错乱。

**修复**：  
引入 UIKit 的 `FieldEditingProbe`，通过监听 `UITextView.textDidBeginEditingNotification` 和 `UITextField.textDidBeginEditingNotification` 来获取真实的输入编辑状态，并在 `editing` 状态上驱动 `holdZone`、`focusedHold` 以及 `model.composerFocused` 更新。

```swift
// 修复代码 - ComposerView.swift
@FocusState private var focused: Bool
@State private var editing = false

private var holdZone: Bool {
    if hold != nil { return holdByZone }
    return !editing && holdAvailable
}

private var focusedHold: Bool {
    if hold != nil { return !holdByZone }
    return editing && holdAvailable
}

TextField(...)
    .focused($focused)
    .background(FieldEditingProbe(editing: $editing))

.onChange(of: editing) { _, now in
    focused = now
    if !now, Date() < holdFocusUntil { focused = true }
}
.onChange(of: editing) { _, now in model.composerFocused = now }
```

`FieldEditingProbe` 的关键实现如下：

```swift
private struct FieldEditingProbe: UIViewRepresentable {
    @Binding var editing: Bool

    func makeUIView(context: Context) -> Probe {
        let view = Probe()
        view.isUserInteractionEnabled = false
        view.onChange = { editing = $0 }
        return view
    }

    final class Probe: UIView {
        var onChange: ((Bool) -> Void)?
        ...
        @objc private func began(_ note: Notification) { if mine(note) { onChange?(true) } }
        @objc private func ended(_ note: Notification) { if mine(note) { onChange?(false) } }
    }
}
```

---

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `1722e459` | fix(ios): hold to talk sends on release, as in WeChat — no edit step |
| `8a4fedf4` | fix(ios): bottom fade is the system scroll edge effect, same as the top |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **操作负担** | 中 | 按住说话松手后不直接发送，用户需要再次点击发送，容易误以为已发送 |
| **交互误导** | 中 | “松手 编辑”文案与微信习惯不符，用户可能在使用时产生困惑 |
| **误触提示** | 低 | 按住不足 1 秒或未识别内容时会弹出“说话时间太短”“没有听清”提示，打断操作 |
| **视觉不一致** | 低 | 底部淡出与顶部系统边缘效果渲染不一致，影响视觉统一性 |
| **输入状态误判** | 中 | 在 iOS 26.1+ `safeAreaBar` 内 `@FocusState` 失效，导致按住说话手势门控可能错误识别输入状态 |

## 经验教训

### 1. 交互模式应与平台心智对齐，避免引入额外编辑步骤

微信“按住说话、松开发送”已经成为广泛的用户心智。原始实现将松手后进入编辑态，虽然提供了更正机会，但违背了用户的预期，并增加了消息未发送的风险。

**行动项**：在涉及跨平台常见交互模式时，提前进行交互评审，明确“直接发送”与“编辑后发送”的用户场景，避免凭空增加步骤。

### 2. 不要依赖 `@FocusState` 判断 `safeAreaBar` 内的输入状态

`safeAreaBar` 改变了 SwiftUI 组件的容器关系，`@FocusState` 在其中可能不会如预期更新。依赖它进行手势门控会导致输入状态误判。

**行动项**：对任何放在 `safeAreaBar` 中的输入控件，统一使用 UIKit 编辑通知或等效的真实编辑状态来源来驱动业务逻辑，并建立组件级回归测试。

### 3. 优先使用系统容器和系统效果，避免自定义渲染造成不一致

底部淡出原来使用 `safeAreaInset` + 自定义 `BottomPageFade`，在 iOS 26.1+ 上已经可以由系统 `safeAreaBar` + 系统滚动边缘效果替代。自定义实现不仅维护成本高，还容易与系统视觉不一致。

**行动项**：建立 iOS 版本能力矩阵，明确哪些 UI 效果应随系统版本切换到系统实现，并在代码 review 中检查是否有可用的系统替代方案。

## 预防措施

### 短期

- [ ] 为 `HoldToTalk.outcome` 补充单元测试，覆盖 0.5 秒临界值、松开发送、上滑取消、过短滑动。
- [ ] 为 `bottomBand` 增加 iOS 26.1+ 与低版本 fallback 的 UI 截图测试。
- [ ] 回归测试 iOS 26.1+ 下 `safeAreaBar` 中的输入框：验证键盘弹出、`editing` 状态变化正确、按住说话手势不会误触发。

### 长期

- [ ] 将 `FieldEditingProbe` 抽象为可复用组件，统一管理 `safeAreaBar` 内的 UIKit 编辑状态。
- [ ] 建立聊天输入区交互规范文档，明确按住说话、直接发送、取消、误触等状态流转。
- [ ] 对 iOS 版本差异引入统一的适配层，将 `safeAreaBar` 与 fallback 路径封装在独立组件中，减少调用方对系统版本的感知。

## 相关文档

- `ios-native/Alma/Chat/ComposerView.swift` - 主要输入区交互、编辑状态探测与按住说话发送逻辑
- `ios-native/Alma/Chat/HoldToTalk.swift` - 按住说话状态机、手势判定和文案
- `ios-native/Alma/Design/Motion.swift` - 底部栏容器、系统滚动边缘效果与 fallback
- `ios-native/Alma/Support/DevFlags.swift` - 开发调试开关（按住说话示例）
- `ios-native/AlmaTests/HoldToTalkTests.swift` - 按住说话单元测试