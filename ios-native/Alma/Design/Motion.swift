// Motion and chrome primitives. Springs are critically damped by default
// (nothing overshoots unless the user flung it), every control answers on
// touch-down, and floating chrome is Liquid Glass on iOS 26 with a
// material fallback on 17 — always one translucent layer, never two.

import SwiftUI

enum Motion {
    /// Default for state changes: settles fast, no overshoot.
    static let snappy = Animation.spring(response: 0.32, dampingFraction: 1.0)
    /// Layout/size changes that should feel weighty but still not bounce.
    static let settle = Animation.spring(response: 0.42, dampingFraction: 1.0)
    /// Only after a flick or drag hand-off, where momentum is expected.
    static let bouncy = Animation.spring(response: 0.4, dampingFraction: 0.8)
}

/// Touch-down feedback for any tappable surface: a small scale + dim that
/// starts the instant the finger lands and releases symmetrically.
struct PressableStyle: ButtonStyle {
    var scale: CGFloat = 0.96
    var dim: Double = 0.85
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed && !reduceMotion ? scale : 1)
            .opacity(configuration.isPressed ? dim : 1)
            .animation(reduceMotion ? .easeOut(duration: 0.12) : Motion.snappy, value: configuration.isPressed)
    }
}

extension ButtonStyle where Self == PressableStyle {
    static var pressable: PressableStyle { PressableStyle() }
    /// For rows and cells: no scale, just a quiet dim.
    static var pressableRow: PressableStyle { PressableStyle(scale: 1, dim: 0.7) }
}

/// Floating chrome that content scrolls under. Glass on iOS 26, a single
/// material layer before that.
struct FloatingChrome<S: Shape>: ViewModifier {
    let shape: S
    var tint: Color? = nil
    var interactive = true

    // Concrete return type on purpose: an opaque `some View` whose underlying
    // type depends on `#available` crashes in swift_getOpaqueTypeMetadata on
    // the iOS 26.0 runtime when built with a newer SDK. Even behind AnyView,
    // 26.0 still faults resolving glassEffect's own result type, so glass
    // starts at 26.1 and 26.0 keeps the material.
    func body(content: Content) -> AnyView {
        if #available(iOS 26.1, *) {
            var glass: Glass = .regular
            if let tint { glass = glass.tint(tint) }
            if interactive { glass = glass.interactive() }
            return AnyView(content.glassEffect(glass, in: shape))
        }
        if let tint {
            return AnyView(content.background(tint, in: shape))
        }
        return AnyView(content.background(.regularMaterial, in: shape))
    }
}

extension View {
    func floatingChrome<S: Shape>(_ shape: S, tint: Color? = nil, interactive: Bool = true) -> some View {
        modifier(FloatingChrome(shape: shape, tint: tint, interactive: interactive))
    }

    /// Soft scroll-edge fade under floating chrome instead of a hard line.
    @ViewBuilder
    func softScrollEdges() -> some View {
        if #available(iOS 26, *) {
            self.scrollEdgeEffectStyle(.soft, for: .all)
        } else {
            self
        }
    }

    /// Reports whether the scroll view is moving (finger, fling or a
    /// programmatic scroll). Nothing before iOS 18, which cannot tell.
    @ViewBuilder
    func onScrollMovement(_ action: @escaping (Bool) -> Void) -> some View {
        if #available(iOS 18, *) {
            self.onScrollPhaseChange { _, phase in action(phase != .idle) }
        } else {
            self
        }
    }

    /// The conversation: a firm edge under the title so text never reads
    /// through it, a soft one under the floating composer.
    @ViewBuilder
    func chatScrollEdges() -> some View {
        if #available(iOS 26, *) {
            self.scrollEdgeEffectStyle(.hard, for: .top).scrollEdgeEffectStyle(.soft, for: .bottom)
        } else {
            self
        }
    }
}
