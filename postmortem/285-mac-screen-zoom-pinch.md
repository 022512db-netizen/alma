# Postmortem: Mac屏幕画面缩放与拖动异常

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-285 |
| **严重级别** | P3 - 一般（界面交互异常） |
| **影响范围** | 使用 iOS 客户端查看并缩放远端 Mac 屏幕的用户；竖屏手持 iPhone 上尤其明显；主要影响交互式 `ScreenStage`，PIP 非交互视图未受影响 |
| **发生时间** | 2026-10-06 14:25 ~ 2026-10-06 15:55 |
| **持续时间** | 约 1.5 小时 |
| **修复 Commits** | 2 个 |

## 事故描述

在 iOS 客户端中，用户在查看远端 Mac 屏幕时进行双指捏合缩放和拖动操作存在问题。第一个问题出现在版本 1.55 中：远端 Mac 画面被固定在一个与其宽高比一致的 letterbox 信箱框内，捏合缩放只是放大信箱框内部的画面，可见窗口本身不会随缩放增大。对于竖屏手持 iPhone 用户来说，远端桌面被挤压成一条横向窄带，缩放后仍只能看到一小条内容，无法有效查看完整桌面。

针对该问题，版本 1.56 引入了新的 `ScreenStage` 交互布局：初始 1 倍时画面仍在房间中央以 letterbox 形式显示，但随着缩放倍率增加，画面展示窗口会随之增大，直至占满整个房间。这个方向是正确的，但该版本在视口 `frame` 上使用了 SwiftUI 默认的 `.center` 对齐，导致缩放后内容 ZStack 超出视口时被居中对齐裁剪，桌面顶部菜单栏被隐藏，且用户无法通过拖动将顶部内容拉回。版本 1.57 修复了这一回归。

本次事故涉及两个连续的缺陷：旧版固定 letterbox 视口导致缩放无效，以及新版视口扩大后因对齐方式错误导致顶部内容不可达。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-06 14:25 | 修复 Mac 屏幕随捏合放大时仍保持 letterbox 窄条的问题；引入可增长 viewport，发布 1.56 | `298a07cd` |
| 2026-10-06 15:55 | 修复 1.56 中放大后远端 Mac 屏幕顶部菜单栏被隐藏且无法拖回的问题；将 frame 对齐改为 topLeading，发布 1.57 | `9910eafb` |

## 根因分析

### 问题 1: 缩放视口被固定为 1 倍 letterbox 信箱框，未随缩放增长

**文件**:
- `ios-native/Alma/Artifacts/ScreenLiveView.swift`
- `ios-native/Alma/Artifacts/ScreenFullView.swift`

**问题**：旧版 `ScreenStage` 使用 `Color.clear.aspectRatio(...)` 生成一个与远端 Mac 屏幕宽高比一致的 1 倍适配区域。`GeometryReader` 获取到的 `geo.size` 就是这个适配区域的大小。后续 `layers` 虽然按照 `zoom.scale` 放大了，但最外层的 `.clipped()` 仍然只裁剪出这个固定的 1 倍适配区域。因此用户在竖屏手机上看到的始终是一个横向窄条，缩放只会放大窄条内部的画面，无法扩大可见视口。同时 `ScreenFullView` 和 `ScreenLiveView` 使用 `VStack { Spacer; stage; Spacer }`，进一步把这条窄带垂直居中，底部留出大量空白。

```swift
// 问题代码 — ScreenLiveView.swift 旧布局
VStack(spacing: 0) {
    Spacer(minLength: 0)
    stage
    Spacer(minLength: 0)
}

// 问题代码 — ScreenStage.body 旧实现
Color.clear
    .aspectRatio(aspect, contentMode: .fit)
    .frame(maxWidth: .infinity)
    .overlay {
        GeometryReader { geo in
            ZStack(alignment: .topLeading) {
                layers
                    .frame(width: geo.size.width * zoom.scale,
                           height: geo.size.height * zoom.scale)
                    .offset(x: zoom.offset.width, y: zoom.offset.height)
                if interactive {
                    PageTouchSurface(size: geo.size,
                                     pageSize: live.displaySize,
                                     zoom: $zoom,
                                     longPress: true) { event in
                        // ...
                    }
                }
            }
            .onChange(of: geo.size) { _, _ in
                if zoom.scale != 1 { zoom = PageZoom() }
            }
        }
    }
    .clipped()
    .background(Color.black)
```

**修复**：新实现将 `ScreenStage` 拆分为交互式和非交互式两条路径。交互式路径使用 `GeometryReader { room in }` 直接获取整个房间尺寸，计算出 1 倍适配尺寸 `fit`，再根据 `zoom.scale` 计算出可增长的 `viewport`：

```swift
// 修复代码 — ScreenStage.body 新交互式路径
if interactive {
    GeometryReader { room in
        let fit = Self.fit(aspect, in: room.size)
        let viewport = CGSize(width: min(room.size.width, fit.width * zoom.scale),
                              height: min(room.size.height, fit.height * zoom.scale))
        ZStack(alignment: .topLeading) {
            layers
                .frame(width: fit.width * zoom.scale,
                       height: fit.height * zoom.scale)
                .offset(x: zoom.offset.width, y: zoom.offset.height)
            PageTouchSurface(size: fit,
                             pageSize: live.displaySize,
                             zoom: $zoom,
                             viewport: viewport,
                             longPress: true) { event in
                // ...
            }
        }
        .frame(width: viewport.width, height: viewport.height)
        .clipped()
        .background(Color.black)
        .frame(width: room.size.width, height: room.size.height)
        .onChange(of: room.size) { _, _ in
            if zoom.scale != 1 { zoom = PageZoom() }
        }
    }
    .transaction { $0.animation = nil }
} else {
    Color.clear
        .aspectRatio(aspect, contentMode: .fit)
        .frame(maxWidth: .infinity)
        .overlay { layers }
        .clipped()
        .background(Color.black)
        .transaction { $0.animation = nil }
}

/// The picture at 1×: as wide as the room allows, or as tall.
static func fit(_ aspect: CGFloat, in room: CGSize) -> CGSize {
    guard room.width > 0, room.height > 0 else { return .zero }
    if room.width / room.height > aspect {
        return CGSize(width: room.height * aspect, height: room.height)
    }
    return CGSize(width: room.width, height: room.width / aspect)
}
```

关键点是 `viewport` 会取“房间尺寸”和“1 倍画面尺寸乘以缩放倍率”中的较小值，因此它会随着缩放倍率增长，上限是整个房间大小。非交互式路径仍保持原来的 letterbox 行为，避免影响 PIP 等场景。

### 问题 2: 手势坐标映射和偏移钳制仍使用固定的 1 倍 `size`，未适配新的可增长视口

**文件**: `ios-native/Alma/Artifacts/LiveSurfaces.swift`

**问题**：`PageTouchSurface` 原本使用 `size` 表示 1 倍 letterbox 窗口，并在 `pagePoint` 中对触摸点做边界钳制，在 `clamp` 中计算拖动偏移上限。当 `viewport` 增加后，如果继续使用 `size` 作为“可见视口”的几何边界，就会导致触摸点在扩大的视口区域内被错误截断，同时拖动偏移也无法按真实视口约束。

```swift
// 问题代码
struct PageTouchSurface: UIViewRepresentable {
    let size: CGSize
    let pageSize: CGSize
    @Binding var zoom: PageZoom
    var longPress = false
    // ...

    func updateUIView(_ v: UIView, context: Context) {
        let c = context.coordinator
        c.size = size
        // ...
    }

    @MainActor final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var size: CGSize = .zero
        // ...

        private func pagePoint(_ p: CGPoint) -> CGPoint {
            let z = zoom.wrappedValue
            let x = (min(max(p.x, 0), size.width) - z.offset.width) / z.scale
            let y = (min(max(p.y, 0), size.height) - z.offset.height) / z.scale
            return CGPoint(x: min(max(x, 0), size.width) * pageScale,
                           y: min(max(y, 0), size.height) * pageScale)
        }

        private func clamp(_ offset: CGSize, scale: CGFloat) -> CGSize {
            CGSize(width: min(0, max(size.width * (1 - scale), offset.width)),
                   height: min(0, max(size.height * (1 - scale), offset.height)))
        }
    }
}
```

**修复**：引入可选参数 `viewport: CGSize? = nil`，默认回退到 `size`，在 `pagePoint` 和 `clamp` 中使用 `viewport` 表示实际可见窗口：

```swift
// 修复代码
struct PageTouchSurface: UIViewRepresentable {
    let size: CGSize
    let pageSize: CGSize
    @Binding var zoom: PageZoom
    /// The box the zoomed page shows through, when it is allowed to grow
    /// past the 1× box (the Mac screen fills the room as it is zoomed);
    /// nil keeps it the size of the page at 1×.
    var viewport: CGSize? = nil
    var longPress = false
    // ...

    func updateUIView(_ v: UIView, context: Context) {
        let c = context.coordinator
        c.size = size
        c.viewport = viewport ?? size
        // ...
    }

    @MainActor final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var size: CGSize = .zero
        var viewport: CGSize = .zero
        // ...

        private func pagePoint(_ p: CGPoint) -> CGPoint {
            let z = zoom.wrappedValue
            let x = (min(max(p.x, 0), viewport.width) - z.offset.width) / z.scale
            let y = (min(max(p.y, 0), viewport.height) - z.offset.height) / z.scale
            return CGPoint(x: min(max(x, 0), size.width) * pageScale,
                           y: min(max(y, 0), size.height) * pageScale)
        }

        private func clamp(_ offset: CGSize, scale: CGFloat) -> CGSize {
            CGSize(width: min(0, max(viewport.width - size.width * scale, offset.width)),
                   height: min(0, max(viewport.height - size.height * scale, offset.height)))
        }
    }
}
```

这里的 `clamp` 保证了缩放后的页面始终覆盖视口：页面左上角不能进入视口内部，远端边缘也不能离开视口。

### 问题 3: 1.56 中视口 frame 使用默认 `.center` 对齐，导致放大后的顶部内容被居中裁剪

**文件**: `ios-native/Alma/Artifacts/ScreenLiveView.swift`

**问题**：第一个修复提交中，`ScreenStage` 的交互式路径虽然把 `ZStack` 的可见区域限制为 `viewport`，但 `.frame(width: viewport.width, height: viewport.height)` 没有显式指定 `alignment`。SwiftUI 中 `.frame(width:height:)` 默认使用 `.center` 对齐。此时 `ZStack` 的实际内容尺寸由 `layers` 决定，为 `fit.width * zoom.scale × fit.height * zoom.scale`，当缩放倍率大于 1 且 `viewport` 小于内容尺寸时，ZStack 会被居中对齐到视口中，顶部溢出部分被裁掉，且用户无法通过拖动手势将其拉回。

```swift
// 问题代码 — 1.56 初版
PageTouchSurface(size: fit, pageSize: live.displaySize, zoom: $zoom, viewport: viewport, longPress: true) { event in
    // ...
}
.frame(width: viewport.width, height: viewport.height)
.clipped()
```

**修复**：第二个提交给 `PageTouchSurface` 显式加上 `.frame(width: viewport.width, height: viewport.height)`，确保触摸区域覆盖视口。同时把外层 viewport frame 的 alignment 改为 `.topLeading`，保证缩放后的页面内容从视口左上角开始布局，顶部溢出不会被居中对齐隐藏：

```swift
// 修复代码 — 1.57
PageTouchSurface(size: fit, pageSize: live.displaySize, zoom: $zoom, viewport: viewport, longPress: true) { event in
    // ...
}
// The touch view covers the box, not the magnified page:
// its origin is the box's, so finger and picture agree.
.frame(width: viewport.width, height: viewport.height)

// Top-leading, never the default centre: the ZStack is as big
// as the magnified page, and centring it in the box would hide
// half the overflow above the top with no way to drag it down.
.frame(width: viewport.width, height: viewport.height, alignment: .topLeading)
.clipped()
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `298a07cd` | 修复 Mac 屏幕随捏合放大时仍保持 letterbox 窄条的问题；引入可增长 viewport，发布 1.56 |
| `9910eafb` | 修复 1.56 中放大后远端 Mac 屏幕顶部菜单栏被隐藏且无法拖回的问题；将 frame 对齐改为 topLeading，发布 1.57 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **缩放体验失效** | 高 | 1.55 中竖屏 iPhone 用户缩放远端 Mac 屏幕时只能看到一条横向窄带，无法获取更多垂直信息 |
| **内容不可达** | 高 | 1.56 中缩放后远端桌面顶部菜单栏被裁剪且无法通过拖动拉回 |
| **触摸坐标偏差** | 中 | 旧 `PageTouchSurface` 使用固定 `size` 计算点击坐标和拖动钳制，在扩大的视口下可能造成点击、滚动或拖动映射错误 |
| **视觉布局异常** | 中 | 旧布局使用 `Spacer` 居中 stage，导致竖屏场景下底部留白、内容显示不合理 |
| **迭代节奏影响** | 低 | 短时间内连续发布 1.56 / 1.57 两个版本，说明 1.56 缺少足够的回归验证 |

## 经验教训

### 1. 可缩放视图中必须显式定义“内容尺寸 / 1 倍适配尺寸 / 视口尺寸 / 缩放倍率 / 偏移量”之间的坐标空间

本次旧实现将“1 倍适配尺寸”和“可见视口尺寸”混为一谈，导致缩放无法扩大可见区域。2. 修复中虽然引入了 `viewport`，但第一次修复仍未完全同步所有几何计算，最终留下了中心对齐裁剪的回归。

**行动项**: 将 `ScreenStage` 和 `PageTouchSurface` 中分散的 `size` / `pageSize` / `viewport` / `zoom` / `offset` 几何参数收敛为单一来源，避免不同模块分别推导坐标空间。

### 2. SwiftUI 中用于裁剪的 `.frame(width:height:)` 必须显式指定 `alignment`

SwiftUI 的 `.frame(width:height:)` 默认 `alignment` 是 `.center`，当子视图内容大于 frame 并配合 `.clipped()` 使用时，顶部或前导位置的溢出内容很容易被静默裁剪。1.56 的回归正是因为缺少显式 `.topLeading`。

**行动项**: 在代码评审清单中增加规则：当 `.frame` 配合 `.clipped()` 使用且子视图可能溢出时，必须显式指定 `alignment`，禁止依赖默认中心对齐。

### 3. 修改布局后需要同步验证手势命中区域和拖动边界

`ScreenStage` 的布局从固定 letterbox 改为可增长 viewport，但如果 `PageTouchSurface` 的命中区域和 `clamp` 逻辑没有同步更新，就会造成“画面显示正确，但手指导航错误”的问题。1.56 中 `PageTouchSurface` 没有显式 frame，也是造成手指导航和画面显示不同源的原因之一。

**行动项**: 为缩放/拖动交互补充回归测试，覆盖：

- 1 倍、中倍、高倍缩放
