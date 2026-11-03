# Postmortem: iOS Duo 显示布局修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-315 |
| **严重级别** | P2 - 中等（显示布局缺陷） |
| **影响范围** | 所有在 iPhone Duo 外接/展开显示模式下关闭半开 Duo，或从详情页返回列表的 iOS 用户 |
| **发生时间** | 2026-11-03 18:05 ~ 22:38 (+0800) |
| **持续时间** | 约 4 小时 33 分钟（按可用修复提交跨度计算） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故由两个相互独立但同属 iOS Duo 显示布局链路的问题组成。

第一个问题发生在 Duo 折叠滑行动画中。`DuoHomeController` 在折叠 Duo 时直接给页视图设置缩放与平移组合的 `transform`，再通过 `UIView.animate` 将其恢复到 `.identity`。当用户从半开状态关闭 Duo 时，窗口会移动到外接显示器，动画过程中会触发多次布局 pass。由于此时视图的 `transform` 不为 identity，布局系统将新的 frame 按缩放系数写入了 bounds。最终 transform 复原后，bounds 仍然保留着被放大的尺寸，出现“930pt 内容显示在 466pt 显示宽度上”的页面过宽问题。

第二个问题发生在 Duo 外侧显示布局的 RailProbe 探针中。返回上一个列表页时，页面会通过返回滑动手势从左侧滑入。在滑入过程中，探针读取到的视图右边缘尚未到达 Duo 右侧 rail，因此错误报告“不在 rail 旁”。页面落地后系统未再次触发布局回调，错误值一直保留，导致列表保持宽侧边距，直到用户滚动后才恢复正常。

以上问题均属于显示布局缺陷，不涉及数据泄漏、权限错乱或持久化数据破坏。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-03 18:05 | 修复关闭半开 iPhone Duo 后页面宽于屏幕的问题 | `af82d7e6` |
| 2026-11-03 22:38 | 修复 Duo 外侧显示下返回列表后宽侧边距残留至滚动的问题 | `14ff3129` |

## 根因分析

### 核心问题：动画可写状态与布局读取时序冲突

两个缺陷的根因虽然不同，但都涉及 iOS 视图/图层动画状态与布局系统之间的竞争：

1. 临时动画直接修改了 `view.transform`，布局 pass 在动画期间读取到了被缩放后的几何状态。
2. 几何探针在交互转场中间态读取了尚未稳定的布局值，并且没有在转场结束后重新读取。

---

### 问题 1：折叠滑行动画使用 `view.transform`，布局 pass 污染 bounds

**文件**: `ios-native/Alma/Threads/DuoHome.swift`  
**相关函数**: `DuoHomeController.animatePaneFrames(from:)`

**问题**：

原实现的折叠滑行动画将起始 position/scale 组合 transform 直接写到 `pane.transform` 上，然后通过 `UIView.animate` 将其恢复为 `.identity`。问题是，在动画进行中窗口移动到外接显示时会触发布局 pass，而此时视图的 model transform 仍是非 identity 状态。UIKit 在该状态下重新设置 frame，会将缩放后的尺寸写入 bounds。即使动画结束后 transform 恢复到 identity，bounds 仍然保持放大后的宽度，最终页面宽度大于屏幕。

```swift
// 问题代码
private func animatePaneFrames(from frames: [(UIView, CGRect)]) {
    guard !frames.isEmpty else { return }
    view.layoutIfNeeded()
    let panes = frames.compactMap { pane, previous -> UIView? in
        guard pane.window != nil else { return nil }
        let target = pane.convert(pane.bounds, to: view)
        guard target.width > 0, target.height > 0 else { return nil }
        pane.transform = CGAffineTransform(
            translationX: previous.midX - target.midX,
            y: previous.midY - target.midY
        )
        .scaledBy(x: previous.width / target.width, y: previous.height / target.height)
        return pane
    }
    UIView.animate(withDuration: 0.32, delay: 0, options: [.beginFromCurrentState, .curveEaseInOut, .allowUserInteraction]) {
        panes.forEach { $0.transform = .identity }
    }
}
```

**修复**：

将折叠滑动改为 `CABasicAnimation`，只作用于图层 presentation，不再修改视图自身的 transform。视图的 model transform 始终保持 identity，因此动画期间即使发生布局 pass，也不会将缩放后的尺寸写入 bounds。

```swift
// 修复代码
private func animatePaneFrames(from frames: [(UIView, CGRect)]) {
    guard !frames.isEmpty else { return }
    view.layoutIfNeeded()
    Self.glide(frames, in: view)
}

static func glide(_ frames: [(UIView, CGRect)], in container: UIView) {
    for (pane, previous) in frames {
        guard pane.window != nil else { continue }
        let target = pane.convert(pane.bounds, to: container)
        guard target.width > 0, target.height > 0 else { continue }
        let from = CGAffineTransform(
            translationX: previous.midX - target.midX,
            y: previous.midY - target.midY
        )
        .scaledBy(x: previous.width / target.width, y: previous.height / target.height)
        let glide = CABasicAnimation(keyPath: "transform")
        glide.fromValue = CATransform3DMakeAffineTransform(from)
        glide.toValue = CATransform3DIdentity
        glide.duration = 0.32
        glide.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        pane.layer.add(glide, forKey: "duoGlide")
    }
}
```

新增测试 `DuoGlideTests.testLayoutDuringGlideKeepsTheFrameItIsGiven` 验证了在 glide 动画期间强制触发布局后，pane 的 bounds 仍保持布局系统给定的正确尺寸。

---

### 问题 2：RailProbe 在转场中间态读取几何值，转场结束后未重新测量

**文件**: `ios-native/Alma/Agents/AgentPaneView.swift`  
**相关代码**: `RailProbe.Probe.check()`

**问题**：

`RailProbe.Probe` 原本只在 `layoutSubviews` 和 `safeAreaInsetsDidChange` 中调用 `check()`，通过判断视图右边缘是否到达窗口右侧 safe area 边缘来确定其是否紧邻 Duo 的 rail。

当用户用返回滑动手势返回列表页时，页面从左侧滑入。在滑入过程中，探针读到的是转场中间态：右边缘尚未到达 rail，因此 `check()` 错误报告 `false`。当页面落地后，系统只移动页面位置，不再触发布局回调，探针没有机会重新计算。因此错误值一直保留到下一次滚动触发布局时才被纠正。

```swift
// 问题代码
private func check() {
    guard let window else { return }
    let insets = window.safeAreaInsets
    // Only a view whose right edge runs up to the rail stands beside
    // it. An open Duo keeps the rail on the window's far right, so
    // ...
        && right >= window.bounds.width - insets.right - 1
    DispatchQueue.main.async { [report] in report(value) }
}
```

**修复**：

增加转场感知能力。当 `check()` 发现当前存在 `transitionCoordinator` 时，标记 `awaitingTransition`，并注册转场完成回调；在转场结束后重置标记并再次调用 `check()`。这确保页面落地后会重新读取最终几何值，而不是沿用转场中间态的旧值。

```swift
// 修复代码
private var awaitingTransition = false

private func check() {
    guard let window else { return }
    if !awaitingTransition, let coordinator = owningController?.transitionCoordinator {
        awaitingTransition = true
        coordinator.animate(alongsideTransition: nil) { [weak self] _ in
            self?.awaitingTransition = false
            self?.check()
        }
    }
    let insets = window.safeAreaInsets
    // Only a view whose right edge runs up to the rail stands beside
    // it. An open Duo keeps the rail on the window's far right, so
    // ...
        && right >= window.bounds.width - insets.right - 1
    DispatchQueue.main.async { [report] in report(value) }
}

private var owningController: UIViewController? {
    var responder: UIResponder? = self
    while let next = responder?.next {
        if let controller = next as? UIViewController { return controller }
        responder = next
    }
    return nil
}
```

新增测试 `RailProbeTests.testBackToAPageBesideTheRailEndsBesideIt` 验证了在带右侧 rail 的显示环境中，返回滑动结束后探针最终会报告 `true`。

---

## 复现步骤

### 场景一：关闭半开 Duo 后页面过宽

1. 在 iPhone Duo 半开状态打开应用并进入页面。
2. 关闭 Duo，使窗口移动到外接显示。
3. 在折叠滑行动画期间发生布局 pass。
4. 观察：页面宽度可能明显大于外接显示屏幕宽度，内容被截断或需要横向滚动。

### 场景二：返回列表后宽侧边距残留

1. 在 Duo 外接显示模式下打开列表页。
2. 进入详情页后，使用返回滑动手势返回列表。
3. 观察：列表页保留宽侧边距。
4. 滚动一次后布局恢复，宽侧边距消失。

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| Duo 折叠滑动手势动画初始实现 | 直接在 `view.transform` 上设置动画状态，动画期间布局 pass 将缩放后的尺寸写入 bounds |
| RailProbe 几何探针初始实现 | 仅在 layout 回调中读取几何值，未覆盖交互转场完成后的重新测量 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `af82d7e6` | fix(ios): closing an iPhone Duo from half open no longer leaves the page wider than the screen |
| `14ff3129` | fix(ios): Duo outer display — going back to a list no longer leaves it with wide side margins until a scroll |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **页面尺寸错误** | 高 | 关闭半开 Duo 后，页面可能保持缩放后的宽度，例如 930pt 内容显示在 466pt 屏幕上 |
| **布局残留** | 中 | 返回列表后，列表保持宽侧边距，内容排版错误，直到用户滚动才恢复 |
| **视觉与交互不适** | 中 | 用户可能看到内容被截断、需要横向滚动，或列表排版明显异常 |
| **数据安全风险** | 无 | 本次不涉及数据泄漏、权限错乱或持久化数据破坏 |

## 经验教训

### 1. 临时动画不应直接修改 `view.transform`

`view.transform` 会影响视图在布局系统中的 frame/bounds 计算。用其承载短暂的视觉动画时，必须假设动画期间可能发生布局 pass。一旦布局写入缩放后的尺寸，动画结束也无法自动恢复。

**行动项**：审查所有直接修改 `view.transform` 实现的过渡动画，优先改为 `CABasicAnimation` 或只作用于 presentation layer 的方案。

### 2. 几何探针必须感知转场完成时机

`layoutSubviews` 和 `safeAreaInsetsDidChange` 不能覆盖所有系统转场。返回滑动等交互转场期间，系统可能只移动视图而不触发布局；如果测量组件只依赖这些回调，就会保留转场中间态的错误值。

**行动项**：对依赖几何位置的布局探针和测量组件，统一接入 `transitionCoordinator` 的完成回调，确保转场落地后重新测量。

### 3. 布局/动画交叉场景需要回归测试

这两个缺陷都属于布局与动画时序竞争，单纯手工测试很难稳定复现。新增的 `DuoGlideTests` 和 `RailProbeTests` 能直接模拟布局 pass 和导航转场，是有效防线。

**行动项**：将新增测试纳入 CI，并扩展 Duo 外接显示相关布局测试。

## 预防措施

### 短期

- [ ] 将 `DuoGlideTests` 和 `RailProbeTests` 纳入 iOS 端 CI 回归测试。
- [ ] 审查 Duo 折叠/展开相关动画是否仍有直接修改 `view.transform` 的逻辑。
- [ ] 在 iPhone Duo + 外接显示真机/模拟环境中人工回归半开关闭和返回手势场景。

### 长期

- [ ] 建立视图转场/动画规范：临时动画只应作用于 presentation layer，禁止非 identity transform 期间触发布局写入。
- [ ] 抽象几何探针的转场感知能力，供所有需要读取布局状态的组件复用。
- [ ] 增加覆盖 Duo 外接显示场景的 UI/E2E 测试，覆盖窗口移动、折叠、返回滑动等关键布局事件。

## 相关文档

- `ios-native/Alma/Threads/DuoHome.swift` - Duo 折叠滑行动画修复，使用 `CABasicAnimation` 替代 `view.transform`
- `ios-native/Alma/Agents/AgentPaneView.swift` - RailProbe 转场完成重新测量修复
- `ios-native/AlmaTests/DuoGlideTests.swift` - glide 动画期间布局 pass 的回归测试
- `ios-native/AlmaTests/RailProbeTests.swift` - 返回滑动后 RailProbe 测量结果的回归测试