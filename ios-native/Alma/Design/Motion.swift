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

/// A soft, jelly-like press for cards: the card squashes a little
/// wider than tall on touch-down and wobbles back on release.
struct JellyStyle: ButtonStyle {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func makeBody(configuration: Configuration) -> some View {
        let pressed = configuration.isPressed && !reduceMotion
        configuration.label
            .scaleEffect(x: pressed ? 0.97 : 1, y: pressed ? 0.93 : 1, anchor: .bottom)
            .animation(
                pressed ? .spring(response: 0.18, dampingFraction: 0.7) : .spring(response: 0.45, dampingFraction: 0.45),
                value: configuration.isPressed
            )
    }
}

extension ButtonStyle where Self == JellyStyle {
    static var jelly: JellyStyle { JellyStyle() }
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
    /// Interactive glass answers touches itself: around or inside a Button
    /// it plays its press and can keep the tap from the button, so a send
    /// or a pill took several tries (the press showing, nothing sent).
    /// Buttons get their press from `.pressable`; glass stays still.
    var interactive = false
    var enabled = true

    // Concrete return type on purpose: an opaque `some View` whose underlying
    // type depends on `#available` crashes in swift_getOpaqueTypeMetadata on
    // the iOS 26.0 runtime when built with a newer SDK. Even behind AnyView,
    // 26.0 still faults resolving glassEffect's own result type, so glass
    // starts at 26.1 and 26.0 keeps the material.
    func body(content: Content) -> AnyView {
        if !enabled { return AnyView(content) }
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
    func floatingChrome<S: Shape>(_ shape: S, tint: Color? = nil, interactive: Bool = false, when enabled: Bool = true) -> some View {
        modifier(FloatingChrome(shape: shape, tint: tint, interactive: interactive, enabled: enabled))
    }

    /// No edge effect: a strip that scrolls sideways inside a page would
    /// otherwise draw its own frosted band behind what it holds.
    @ViewBuilder
    func noScrollEdges() -> some View {
        if #available(iOS 26, *) {
            self.scrollEdgeEffectHidden(true, for: .all)
        } else {
            self
        }
    }

    /// A band pinned over the top of a scroll view. On iOS 26 it is a bar:
    /// the scroll edge effect runs under it the way it does under the
    /// toolbar, so rows blur out behind it instead of showing through.
    /// (AnyView and 26.1 for the reason FloatingChrome gives.)
    func topBand<Band: View>(@ViewBuilder _ band: () -> Band) -> AnyView {
        if #available(iOS 26.1, *) {
            return AnyView(safeAreaBar(edge: .top, spacing: 0, content: band))
        }
        return AnyView(safeAreaInset(edge: .top, spacing: 0, content: band))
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

    /// Reports whether the content has scrolled up past `distance` from its
    /// top. Nothing before iOS 18, which cannot tell.
    @ViewBuilder
    func onScrolledPast(_ distance: CGFloat, _ action: @escaping (Bool) -> Void) -> some View {
        if #available(iOS 18, *) {
            self.onScrollGeometryChange(for: Bool.self) { $0.contentOffset.y + $0.contentInsets.top > distance } action: { _, past in action(past) }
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

    /// Reports a finger taking hold of the scroll view (true) and the
    /// scroll coming to rest after it (false). Nothing before iOS 18.
    @ViewBuilder
    func onScrollDrag(_ action: @escaping (Bool) -> Void) -> some View {
        if #available(iOS 18, *) {
            self.onScrollPhaseChange { old, new in
                if new == .interacting {
                    action(true)
                } else if new == .idle, old == .interacting || old == .decelerating {
                    action(false)
                }
            }
        } else {
            self
        }
    }

    /// A conversation opens at its end; a short one starts at the top, as a
    /// page does, rather than sitting on the composer under an empty screen.
    /// When rows grow it keeps the end in place only while following, so
    /// a reader scrolled up stays on what they are reading.
    @ViewBuilder
    func chatScrollAnchor(following: Bool) -> some View {
        if #available(iOS 18, *) {
            self.defaultScrollAnchor(.bottom, for: .initialOffset)
                .defaultScrollAnchor(.top, for: .alignment)
                .defaultScrollAnchor(following ? .bottom : .top, for: .sizeChanges)
        } else {
            self.defaultScrollAnchor(.bottom)
        }
    }

    /// Calls `action` when the scroll view rests past the end of its
    /// content: rows that shrank, or a shorter session, leave the offset
    /// where nothing is drawn, and the page reads blank until scrolled.
    @ViewBuilder
    func onRestPastEnd(_ action: @escaping () -> Void) -> some View {
        if #available(iOS 18, *) {
            self.modifier(PastEndWatch(action: action))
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

@available(iOS 18, *)
private struct PastEndWatch: ViewModifier {
    let action: () -> Void
    @State private var past = false
    @State private var idle = true

    func body(content: Content) -> some View {
        content
            .onScrollGeometryChange(for: Bool.self) { g in
                let end = max(g.contentSize.height + g.contentInsets.bottom - g.containerSize.height, -g.contentInsets.top)
                return g.contentOffset.y > end + 1
            } action: { _, now in
                past = now
                if now && idle { action() }
            }
            // A pull past the end while dragging is the reader's bounce.
            .onScrollPhaseChange { _, phase in
                idle = phase == .idle
                if idle && past { action() }
            }
    }
}
