# Postmortem: 个人页顶部模糊区域调整

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-324 |
| **严重级别** | P3 - 低 (视觉体验问题) |
| **影响范围** | iOS 个人主页所有用户（视觉表现问题） |
| **发生时间** | 2026-11-04 ~ 2026-11-04 |
| **持续时间** | 约 15 分钟（修复窗口；问题自功能实现起持续存在） |
| **修复 Commits** | 2 个 |

## 事故描述

在 iOS 个人主页顶部，原本设计应参照 Muse 的视觉效果：控制元素（Alma 和切换开关）浮在对话内容上方，没有硬边条，滚动上来的内容只在屏幕顶部非常窄的区域内逐渐模糊并消失，完全无灰色色调。然而，实际实现中自定义的模糊条使用毛玻璃材质（`.ultraThinMaterial`）并叠加了页面颜色透明度，导致顶部出现一片明显的灰色条带，模糊区域过宽且带有不该出现的色调。第一次修复尝试将模糊区域收窄至状态栏高度附近，但继续使用了 `.ultraThinMaterial`，使得窄条依然呈现为灰色横条。第二次修复才从根本上移除了自定义模糊条，改用 iOS 26.1+ 的系统滚动边缘效果和 `topBand`，实现了无色调的渐进模糊，并使 Alma 和切换开关保持清晰。该问题属于视觉表现缺陷，无数据丢失或功能异常，但影响了用户对应用精致度的感知。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 11:52 | 第一次修复：将顶部模糊收窄为约状态栏高度的细条，去除页面色叠加 | `c1db911b` |
| 2026-11-04 12:07 | 第二次修复：移除自定义毛玻璃模糊条，改用系统渐进滚动边缘模糊 | `1f325c05` |

## 根因分析

### 问题 1: 自定义模糊条使用毛玻璃材质并叠加页面颜色，形成灰色条带

**文件**: `ios-native/Alma/Personal/PersonalHomeView.swift`

**问题**：原始的 `PersonalTopFade` 组件使用 `Rectangle().fill(.ultraThinMaterial)` 加上 `Theme.Personal.page.opacity(0.55)` 的叠加，并通过 `LinearGradient` 遮罩控制淡出。毛玻璃材质本身带有灰色半透明效果，叠加上页面颜色后进一步加深了灰色调，且渐变停止点（0 → 0.5 → 0.72 → 1）使模糊一直延伸到 header 底部以下 28pt 处，造成用户看到一条明显的灰色模糊带，而不是预期的无色调细微过渡。

```swift
// 问题代码（原始实现）
private struct PersonalTopFade: View {
    static let tail: CGFloat = 28
    @Environment(\.accessibilityReduceTransparency) private var solid

    var body: some View {
        ZStack {
            if solid {
                Theme.Personal.page
            } else {
                Rectangle().fill(.ultraThinMaterial)
                Theme.Personal.page.opacity(0.55)
            }
        }
        .mask {
            LinearGradient(stops: [
                .init(color: .black, location: 0),
                .init(color: .black, location: 0.5),
                .init(color: .black.opacity(0.75), location: 0.72),
                .init(color: .clear, location: 1),
            ], startPoint: .top, endPoint: .bottom)
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}
```

**修复**（第一次修复）：去掉页面颜色叠加，改用 `SwiftUI.Group` 包裹纯毛玻璃矩形；将尾巴长度从 28 减至 22；调整遮罩停止点为 0、0.45、1，使模糊仅在最顶部非常窄的区域内快速淡出。

```swift
// 第一次修复后的代码
private struct PersonalTopFade: View {
    static let tail: CGFloat = 22
    @Environment(\.accessibilityReduceTransparency) private var solid

    var body: some View {
        SwiftUI.Group {
            if solid {
                Theme.Personal.page
            } else {
                Rectangle().fill(.ultraThinMaterial)
            }
        }
        .mask {
            LinearGradient(stops: [
                .init(color: .black, location: 0),
                .init(color: .black, location: 0.45),
                .init(color: .clear, location: 1),
            ], startPoint: .top, endPoint: .bottom)
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}
```

### 问题 2: 第一次修复后仍保留 `.ultraThinMaterial`，窄条依然显示为灰色横条

**文件**: `ios-native/Alma/Personal/PersonalHomeView.swift`

**问题**：第一次修复虽然将模糊区域收窄至状态栏高度附近，但依然使用 `Rectangle().fill(.ultraThinMaterial)`。在 iOS 上 `.ultraThinMaterial` 会渲染出一层带灰色调的半透明材质，即使很窄也会被用户感知为一条灰色横条，与 Muse 的无色调模糊效果不符。此外，第一次修复引入了 `GeometryReader` 来计算模糊条高度并通过 overlay 叠加在内容上，这种方式使 Alma 和切换按钮保持清晰，但模糊效果本身仍不理想。

```swift
// 问题代码（第一次修复后的 PersonalHeaderBar）
private struct PersonalHeaderBar<H: View>: ViewModifier {
    let header: H

    func body(content: Content) -> some View {
        GeometryReader { g in
            content
                // Under the header, so Alma and the buttons stay sharp.
                .overlay(alignment: .top) {
                    VStack(spacing: 0) {
                        PersonalTopFade().frame(height: max(g.safeAreaInsets.top, 20) + PersonalTopFade.tail)
                        Spacer(minLength: 0)
                    }
                    .ignoresSafeArea(edges: .top)
                }
                .safeAreaInset(edge: .top, spacing: 0) { header }
        }
    }
}
```

**修复**（第二次修复）：完全移除 `PersonalTopFade` 组件以及 `PersonalHeaderBar` 中的 `GeometryReader` 叠加逻辑，改为 `content.topBand { header }`，让头部成为一个真正的滚动边缘条。这样模糊不再由自定义材质产生，而是交给系统处理。

```swift
// 第二次修复后的代码
private struct PersonalHeaderBar<H: View>: ViewModifier {
    let header: H

    func body(content: Content) -> some View {
        content.topBand { header }
    }
}
```

### 问题 3: iOS 26+ 顶部滚动边缘效果被禁用，依赖自定义模糊条

**文件**: `ios-native/Alma/Design/Motion.swift`

**问题**：在 `chatScrollEdges(floatingTop:)` 方法中，对于 `floatingTop` 为 true 的情况（即个人会话），之前的逻辑是 `self.scrollEdgeEffectHidden(true, for: .top)`，这完全禁用了系统在顶部的滚动边缘模糊，改为依赖自定义的 `PersonalTopFade` 提供模糊效果。当自定义模糊条在第二次修复中被移除后，如果不调整此设置，滚动到顶部时内容将直接透过 header 与状态栏区域，Alma 和切换按钮下方的文字会与控件视觉重叠且没有任何模糊过渡，不符合预期。

```swift
// 问题代码（Motion.swift 原始实现）
@ViewBuilder
func chatScrollEdges(floatingTop: Bool = false) -> some View {
    if #available(iOS 26, *), floatingTop {
        self.scrollEdgeEffectHidden(true, for: .top).scrollEdgeEffectStyle(.soft, for: .bottom)
    } else if #available(iOS 26, *) {
        self.scrollEdgeEffectStyle(.hard, for: .top).scrollEdgeEffectStyle(.soft, for: .bottom)
    } else {
        // 其他版本处理
    }
}
```

**修复**：将 `floatingTop` 为 true 的 iOS 26+ 分支改为 `self.scrollEdgeEffectStyle(.soft, for: .all)`，对顶部也启用系统软滚动边缘效果，使内容在滚动到顶部时从屏幕边缘到 header 底部产生自然的渐进模糊，且无任何灰色色调。

```swift
// 修复后的代码
@ViewBuilder
/// `floatingTop`: a soft edge at the top too (the personal conversation,
/// whose controls float over the rows the way Muse's do: the rows blur
/// out progressively under them, with no band).
func chatScrollEdges(floatingTop: Bool = false) -> some View {
    if #available(iOS 26, *), floatingTop {
        self.scrollEdgeEffectStyle(.soft, for: .all)
    } else if #available(iOS 26, *) {
        self.scrollEdgeEffectStyle(.hard, for: .top).scrollEdgeEffectStyle(.soft, for: .bottom)
    } else {
        // 其他版本处理
    }
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `c1db911b` | fix(ios): the personal page's top blur is a thin strip, like Muse's |
| `1f325c05` | fix(ios): the personal page's top is the system's progressive blur, no grey band |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉缺陷** | 中 | 顶部模糊区域呈现灰色条带，与 Muse 风格不符，影响界面美观 |
| **体验割裂** | 低 | 模糊带宽度和淡出效果不稳定，滚动时视觉过渡生硬 |
| **无障碍影响** | 低 | 第一次修复前减少透明度时使用页面纯色背景，可能与其他内容对比不足 |
| **代码维护性** | 低 | 自定义模糊叠加方案复杂，增加了后续修改和调试成本 |

## 经验教训

### 1. 优先使用系统提供的滚动边缘效果，避免自定义毛玻璃模糊

在 iOS 26+ 上，系统已经提供了 `scrollEdgeEffectStyle` 用于处理滚动内容到达边缘时的渐进模糊，效果自然且无色调。自定义实现时使用 `.ultraThinMaterial` 极易引入灰色调，与设计目标偏离。应当优先采用系统能力，仅在系统不支持时才考虑自定义实现。

**行动项**: 审查所有 iOS 26+ 的自定义模糊/边缘效果实现，评估是否能替换为系统 API。

### 2. 避免在透明模糊上叠加具有色调的材质或颜色

`.ultraThinMaterial` 本身带有半透明灰色，即使很窄也会被感知为灰条。如果要实现“无色调的模糊”，应使用纯模糊效果（如系统 `UIVisualEffectView` 的模糊样式或 `scrollEdgeEffectStyle`），而不是叠加颜色或使用带色调的材质。

**行动项**: 建立 UI 组件视觉规范，明确不同模糊效果的适用场景和预期色调；对模糊类组件进行视觉回归测试。

### 3. 视觉缺陷不应在原方案上反复打补丁，应重新评估方案

第一次修复仅在原有 `PersonalTopFade` 基础上调整高度和遮罩，没有从根本上解决灰色调问题，导致需要第二次立即修复。遇到视觉实现与参照不符时，应停下评估方案是否符合根本目标，而不是继续在错误的方向上修补。

**行动项**: 视觉修复前先进行方案评审，明确目标效果和技术实现路径；对参照实现（如 Muse）进行对比测试。

## 预防措施

### 短期

- [ ] 回归测试个人页顶部在 iOS 26.0、26.1 及更低版本上的模糊表现
- [ ] 检查其他页面是否使用了类似的 `.ultraThinMaterial` 自定义模糊并可能产生灰条
- [ ] 增加视觉回归截图测试，覆盖个人页顶部滚动场景

### 长期

- [ ] 建立统一模糊效果组件库，基于系统 `scrollEdgeEffectStyle` 和 `UIVisualEffectView`
- [ ] 在 UI 修改中引入设计评审流程，确保视觉实现匹配参考应用风格
- [ ] 记录 iOS 不同版本系统模糊行为的差异，形成适配指南

## 相关文档

- `ios-native/Alma/Personal/PersonalHomeView.swift` - 个人页头部实现，包含 `PersonalHeaderBar` 和 `PersonalTopFade`
- `ios-native/Alma/Design/Motion.swift` - 滚动边缘效果定义，`chatScrollEdges(floatingTop:)` 用于控制顶部/底部边缘模糊行为