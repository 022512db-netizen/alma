// Swipe right on a message bubble to reply (Telegram/WhatsApp-style):
// pulls the bubble right with rubber-band physics, reveals a circular
// reply arrow badge on the leading side, ticks haptics when crossing
// the trigger threshold, and on release invokes `thread.beginReply(...)`
// so the composer shows the quote strip and opens the keyboard.
//
// Driven by a lightweight UIKit UIPanGestureRecognizer attached to the
// enclosing chat UIScrollView (never a SwiftUI DragGesture on the row)
// so vertical scrolling, left-edge back swipes, horizontal scrolling in
// code blocks / tables, long-press context menus, and TurnRail stay
// completely conflict-free.

import SwiftUI
import UIKit
import WebKit

/// Pure geometry, gating, rubber-band physics, and eligibility rules for
/// swipe-to-reply. Shared conceptually with Android's `SwipeReplyMetrics`.
enum SwipeReplyMetrics {
    /// Left-edge bezel reserved for navigation back-swipe (`EdgeSwipeBack` = 28pt).
    static let edgeExclusion: CGFloat = 28
    /// Minimum horizontal travel (pt) before locking a swipe.
    static let activationSlop: CGFloat = 12
    /// Required `dx / |dy|` ratio so diagonal vertical scrolls never lock.
    static let horizontalSlopeRatio: CGFloat = 1.35
    /// Positive horizontal pull (pt) past lock at which reply arms & ticks.
    static let triggerThreshold: CGFloat = 52
    /// Retreat hysteresis threshold (pt): dragging back below this disarms
    /// the reply so micro-jitter at the trigger point cannot spam haptics or
    /// fail on thumb lift-off, while sliding back cancels cleanly.
    static let disarmThreshold: CGFloat = 44
    /// Asymptotic upper bound (pt) for visual rubber-band pull offset.
    static let maxTranslation: CGFloat = 68
    /// Circular reply arrow badge diameter (pt).
    static let badgeSize: CGFloat = 32
    /// Messages taller than this anchor the badge near the finger's start Y
    /// instead of dead-center (which could sit off-screen on long replies).
    static let tallContentThreshold: CGFloat = 120
    static let badgeVerticalPadding: CGFloat = 6

    enum LockDecision: Equatable, Sendable {
        case undecided
        case lockHorizontal
        case reject
    }

    /// True when the touch starts inside the left-edge back-swipe zone.
    static func isInEdgeBackZone(startX: CGFloat, edgeInset: CGFloat = edgeExclusion) -> Bool {
        startX < edgeInset
    }

    /// Decides whether an accumulated `(dx, dy)` drag locks horizontal,
    /// rejects (yielding to vertical scroll or leftward motion), or waits.
    static func evaluateLock(dx: CGFloat, dy: CGFloat, slop: CGFloat = activationSlop) -> LockDecision {
        if dx <= -slop { return .reject }
        let adx = abs(dx)
        let ady = abs(dy)
        if dx >= slop && dx > ady * horizontalSlopeRatio { return .lockHorizontal }
        if ady >= slop && adx <= ady * horizontalSlopeRatio { return .reject }
        return .undecided
    }

    /// UIKit `gestureRecognizerShouldBegin` direction check once pan
    /// hysteresis has passed.
    static func shouldBeginPan(dx: CGFloat, dy: CGFloat) -> Bool {
        dx > 0 && dx > abs(dy) * horizontalSlopeRatio
    }

    /// Smooth C1-continuous rubber-band curve: 1:1 linear up to
    /// `triggerThreshold`, then hyperbolically damped toward `maxTranslation`.
    static func visualOffset(rawTranslation: CGFloat) -> CGFloat {
        guard rawTranslation > 0 else { return 0 }
        if rawTranslation <= triggerThreshold { return rawTranslation }
        let extra = rawTranslation - triggerThreshold
        let headroom = maxTranslation - triggerThreshold
        guard headroom > 0 else { return triggerThreshold }
        return triggerThreshold + headroom * (extra / (extra + headroom))
    }

    /// Normalized pull progress in `[0, 1]`.
    static func progress(rawTranslation: CGFloat) -> CGFloat {
        guard triggerThreshold > 0 else { return 0 }
        return min(max(rawTranslation / triggerThreshold, 0), 1)
    }

    /// Leading-side badge center X so it glides cleanly into the gap opened
    /// by the bubble without overlapping it.
    static func badgeCenterX(visualOffset: CGFloat, progress: CGFloat) -> CGFloat {
        if visualOffset <= triggerThreshold {
            return -8 + progress * 26
        }
        return 18 + (visualOffset - triggerThreshold) * 0.25
    }

    /// Vertical badge center Y: centered on normal bubbles, or anchored near
    /// the finger's start Y (clamped inside the row) on tall messages.
    static func badgeCenterY(touchY: CGFloat?, contentHeight: CGFloat) -> CGFloat {
        guard contentHeight > 0 else { return 0 }
        guard contentHeight > tallContentThreshold, let touchY else {
            return contentHeight / 2
        }
        let margin = badgeSize / 2 + badgeVerticalPadding
        guard contentHeight > margin * 2 else { return contentHeight / 2 }
        return min(max(touchY, margin), contentHeight - margin)
    }

    /// Badge opacity in `[0, 1]` from pull progress.
    static func badgeAlpha(progress: CGFloat) -> Double {
        let normalized = (progress - 0.08) / 0.55
        return Double(min(max(normalized, 0), 1))
    }

    /// Badge scale: grows smoothly with progress and pops slightly on arm;
    /// stays steady (`1.0`) under Reduce Motion.
    static func badgeScale(progress: CGFloat, armed: Bool, reduceMotion: Bool) -> CGFloat {
        if reduceMotion { return 1 }
        if armed { return 1.12 }
        return 0.55 + 0.45 * min(max(progress, 0), 1)
    }

    /// Eligibility for swipe-to-reply: non-optimistic, non-streaming,
    /// not currently editing, non-system role, and non-empty quotable text.
    static func canReply(
        hasThread: Bool,
        isOptimistic: Bool,
        isStreaming: Bool,
        isEditing: Bool,
        role: MessageRole,
        replyText: String?
    ) -> Bool {
        guard hasThread, !isOptimistic, !isStreaming, !isEditing, role != .system else { return false }
        guard let text = replyText else { return false }
        return !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }
}

/// Pure swipe-to-reply interaction state machine (tracks drag offset,
/// threshold arming, retreat/re-arm haptic transitions, and release commit).
struct SwipeReplyState: Equatable, Sendable {
    private(set) var active = false
    private(set) var rawTranslation: CGFloat = 0
    private(set) var armed = false

    var visualOffset: CGFloat { SwipeReplyMetrics.visualOffset(rawTranslation: rawTranslation) }
    var progress: CGFloat { SwipeReplyMetrics.progress(rawTranslation: rawTranslation) }

    mutating func begin() {
        active = true
        rawTranslation = 0
        armed = false
    }

    /// Updates horizontal pull distance. Returns `true` on the exact crossing
    /// where a threshold haptic tick should fire.
    @discardableResult
    mutating func update(rawTranslation dx: CGFloat) -> Bool {
        guard active else { return false }
        let clamped = max(0, dx)
        rawTranslation = clamped
        if !armed, clamped >= SwipeReplyMetrics.triggerThreshold {
            armed = true
            return true
        }
        if armed, clamped < SwipeReplyMetrics.disarmThreshold {
            armed = false
        }
        return false
    }

    /// Ends the gesture on finger lift. Returns `true` if reply should trigger.
    @discardableResult
    mutating func end() -> Bool {
        let shouldReply = active && armed
        active = false
        rawTranslation = 0
        armed = false
        return shouldReply
    }

    /// Cancels an interrupted gesture without triggering reply.
    mutating func cancel() {
        active = false
        rawTranslation = 0
        armed = false
    }
}

// MARK: - SwiftUI Modifier & Badge

extension View {
    /// Right-swipe gesture on a message bubble / text block to quick-reply.
    func swipeToReply(enabled: Bool, onReply: @escaping () -> Void) -> some View {
        modifier(SwipeReplyModifier(enabled: enabled, onReply: onReply))
    }
}

private struct SwipeReplyModifier: ViewModifier {
    let enabled: Bool
    let onReply: () -> Void

    @State private var state = SwipeReplyState()
    @State private var touchY: CGFloat?
    @State private var contentHeight: CGFloat = 0
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var snapBackAnimation: Animation {
        reduceMotion ? .easeOut(duration: 0.15) : Motion.snappy
    }

    func body(content: Content) -> some View {
        let offset = state.visualOffset
        let progress = state.progress
        let armed = state.armed
        content
            .offset(x: offset)
            .background(alignment: .topLeading) {
                if offset > 0.5 {
                    let cx = SwipeReplyMetrics.badgeCenterX(visualOffset: offset, progress: progress)
                    let cy = SwipeReplyMetrics.badgeCenterY(touchY: touchY, contentHeight: contentHeight)
                    let half = SwipeReplyMetrics.badgeSize / 2
                    SwipeReplyBadge(progress: progress, armed: armed, reduceMotion: reduceMotion)
                        .offset(x: cx - half, y: cy - half)
                        .transition(reduceMotion ? .opacity : .opacity.combined(with: .scale(scale: 0.6)))
                        .allowsHitTesting(false)
                        .accessibilityHidden(true)
                }
            }
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { contentHeight = $0 }
            .background {
                SwipeReplyAnchor(
                    enabled: enabled,
                    onBegan: { y in
                        touchY = y
                        state.begin()
                    },
                    onChanged: { dx in
                        if state.update(rawTranslation: dx) {
                            Haptics.impact(.light)
                        }
                    },
                    onEnded: {
                        var shouldReply = false
                        withAnimation(snapBackAnimation) {
                            shouldReply = state.end()
                        }
                        if shouldReply {
                            onReply()
                        }
                    },
                    onCancelled: {
                        withAnimation(snapBackAnimation) {
                            state.cancel()
                        }
                    }
                )
            }
            .onChange(of: enabled) { _, now in
                if !now, state.active || state.visualOffset > 0 {
                    withAnimation(snapBackAnimation) {
                        state.cancel()
                    }
                }
            }
    }
}

private struct SwipeReplyBadge: View {
    let progress: CGFloat
    let armed: Bool
    let reduceMotion: Bool

    var body: some View {
        let size = SwipeReplyMetrics.badgeSize
        let scale = SwipeReplyMetrics.badgeScale(progress: progress, armed: armed, reduceMotion: reduceMotion)
        let alpha = SwipeReplyMetrics.badgeAlpha(progress: progress)
        ZStack {
            Circle()
                .fill(armed ? Theme.Personal.primary : Theme.Personal.glassLight)
                .overlay {
                    Circle().strokeBorder(armed ? Color.clear : Theme.Personal.glassEdge, lineWidth: 0.5)
                }
            Image(systemName: "arrowshape.turn.up.left.fill")
                .font(.system(size: 13.5, weight: .semibold))
                .foregroundStyle(armed ? Theme.Personal.onPrimary : Theme.Text.secondary)
        }
        .frame(width: size, height: size)
        .scaleEffect(scale)
        .opacity(alpha)
        .animation(reduceMotion ? .easeOut(duration: 0.12) : Motion.pop, value: armed)
    }
}

// MARK: - UIKit Pan Gesture Bridge

/// Dedicated pan recognizer subclass so delegates can distinguish it cleanly.
private final class SwipeReplyPanGestureRecognizer: UIPanGestureRecognizer {}

/// Non-hit-blocking UIKit anchor that attaches a single-finger horizontal pan
/// recognizer to the enclosing chat `UIScrollView`, scoped strictly to this
/// view's bounds. Keeps vertical scrolling, left-edge back swipes, inner
/// horizontal scrollers (code blocks / tables / math), widgets, long-press
/// context menus, and TurnRail untouched.
private struct SwipeReplyAnchor: UIViewRepresentable {
    let enabled: Bool
    let onBegan: (CGFloat) -> Void
    let onChanged: (CGFloat) -> Void
    let onEnded: () -> Void
    let onCancelled: () -> Void

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> AnchorView {
        let view = AnchorView()
        view.isUserInteractionEnabled = false
        view.backgroundColor = .clear
        view.coordinator = context.coordinator
        context.coordinator.anchor = view
        context.coordinator.parent = self
        return view
    }

    func updateUIView(_ view: AnchorView, context: Context) {
        context.coordinator.parent = self
        context.coordinator.setEnabled(enabled)
        context.coordinator.attachIfNeeded(from: view)
    }

    static func dismantleUIView(_ view: AnchorView, coordinator: Coordinator) {
        coordinator.detach()
    }

    final class AnchorView: UIView {
        weak var coordinator: Coordinator?

        override func didMoveToWindow() {
            super.didMoveToWindow()
            if window != nil {
                coordinator?.attachIfNeeded(from: self)
            } else {
                coordinator?.detach()
            }
        }

        override func layoutSubviews() {
            super.layoutSubviews()
            if window != nil {
                coordinator?.attachIfNeeded(from: self)
            }
        }
    }

    @MainActor final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var parent: SwipeReplyAnchor?
        weak var anchor: AnchorView?
        private weak var scrollView: UIScrollView?
        private weak var navController: UINavigationController?
        private var pan: SwipeReplyPanGestureRecognizer?
        private var enabled = false

        func setEnabled(_ on: Bool) {
            enabled = on
            pan?.isEnabled = on
        }

        func attachIfNeeded(from view: UIView) {
            guard view.window != nil else { return }
            if let sv = scrollView, pan != nil, view.isDescendant(of: sv) {
                pan?.isEnabled = enabled
                return
            }
            guard let sv = Self.findChatScrollView(from: view) else { return }
            navController = Self.findNavController(from: sv)
            if scrollView === sv, pan != nil {
                pan?.isEnabled = enabled
                return
            }
            detach()
            let g = SwipeReplyPanGestureRecognizer(target: self, action: #selector(handlePan(_:)))
            g.maximumNumberOfTouches = 1
            g.cancelsTouchesInView = true
            g.delaysTouchesBegan = false
            g.delaysTouchesEnded = false
            g.isEnabled = enabled
            g.delegate = self
            sv.addGestureRecognizer(g)
            scrollView = sv
            pan = g
        }

        func detach() {
            if let g = pan {
                g.view?.removeGestureRecognizer(g)
                pan = nil
            }
            scrollView = nil
            navController = nil
        }

        private static func findChatScrollView(from view: UIView) -> UIScrollView? {
            var cur = view.superview
            var fallback: UIScrollView?
            while let v = cur {
                if let sv = v as? UIScrollView {
                    if sv.alwaysBounceVertical || !sv.alwaysBounceHorizontal {
                        return sv
                    }
                    if fallback == nil { fallback = sv }
                }
                cur = v.superview
            }
            return fallback
        }

        private static func findNavController(from view: UIView) -> UINavigationController? {
            var r: UIResponder? = view
            while let cur = r {
                if let nav = cur as? UINavigationController { return nav }
                r = cur.next
            }
            return nil
        }

        /// True if `touched` sits inside a horizontally scrollable inner
        /// view (code block, markdown table, math formula), WebView widget,
        /// or interactive slider that owns horizontal drags.
        private static func shouldIgnoreTouchView(_ touched: UIView?, stoppingAt chatScroll: UIScrollView) -> Bool {
            guard let touched, touched.isDescendant(of: chatScroll) else { return true }
            var cur: UIView? = touched
            while let v = cur, v !== chatScroll {
                if let inner = v as? UIScrollView, inner.isScrollEnabled,
                   inner.contentSize.width > inner.bounds.width + 1 {
                    return true
                }
                if v is WKWebView || v is UISlider || v is UISwitch {
                    return true
                }
                cur = v.superview
            }
            return false
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldReceive touch: UITouch) -> Bool {
            guard enabled,
                  let anchor,
                  let window = anchor.window,
                  !anchor.isHidden,
                  anchor.alpha >= 0.01,
                  let scrollView,
                  !scrollView.isDecelerating else { return false }
            // Ignore touches outside this bubble/row's bounds.
            let local = touch.location(in: anchor)
            guard anchor.bounds.contains(local) else { return false }
            // Ignore touches in left-edge back-swipe bezel (both window & pane edges).
            let windowX = touch.location(in: window).x
            let paneMinX = scrollView.convert(scrollView.bounds, to: window).minX
            let paneX = windowX - paneMinX
            if SwipeReplyMetrics.isInEdgeBackZone(startX: windowX)
                || SwipeReplyMetrics.isInEdgeBackZone(startX: paneX) {
                return false
            }
            // Never steal from inner horizontal scrollers (code blocks / tables),
            // WebView widgets, or floating overlays outside `scrollView`.
            if Self.shouldIgnoreTouchView(touch.view, stoppingAt: scrollView) {
                return false
            }
            return true
        }

        func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
            guard enabled, let pan = g as? UIPanGestureRecognizer, let view = pan.view else { return false }
            let t = pan.translation(in: view)
            if t != .zero {
                return SwipeReplyMetrics.shouldBeginPan(dx: t.x, dy: t.y)
            }
            let v = pan.velocity(in: view)
            return SwipeReplyMetrics.shouldBeginPan(dx: v.x, dy: v.y)
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRequireFailureOf other: UIGestureRecognizer) -> Bool {
            if other is UIScreenEdgePanGestureRecognizer { return true }
            if let nav = navController {
                if other === nav.interactivePopGestureRecognizer { return true }
                // EdgeSwipeBack installs its own left-edge UIPanGestureRecognizer on the nav bar's pop view.
                if other is UIPanGestureRecognizer, other.view === nav.interactivePopGestureRecognizer?.view {
                    if #available(iOS 26.0, *), other === nav.interactiveContentPopGestureRecognizer {
                        return false
                    }
                    return true
                }
            }
            return false
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldBeRequiredToFailBy other: UIGestureRecognizer) -> Bool {
            if other === scrollView?.panGestureRecognizer { return true }
            if #available(iOS 26.0, *), let nav = navController, other === nav.interactiveContentPopGestureRecognizer {
                return true
            }
            return false
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool {
            if other === scrollView?.panGestureRecognizer { return false }
            if other is UIPanGestureRecognizer, other.view is UIScrollView { return false }
            if other is SwipeReplyPanGestureRecognizer { return false }
            if other is TurnRailPress || other is UILongPressGestureRecognizer || other is UITapGestureRecognizer { return false }
            if other is UIScreenEdgePanGestureRecognizer { return false }
            if let nav = navController {
                if other === nav.interactivePopGestureRecognizer { return false }
                if other is UIPanGestureRecognizer, other.view === nav.interactivePopGestureRecognizer?.view { return false }
                if #available(iOS 26.0, *), other === nav.interactiveContentPopGestureRecognizer { return false }
            }
            // Never coexist with UIKit context menus, text selection, or drag-lift recognizers.
            let name = String(describing: type(of: other))
            if name.contains("ContextMenu")
                || name.contains("ClickPresentation")
                || name.contains("TextSelection")
                || name.contains("DragLift")
                || name.contains("LongPress") {
                return false
            }
            // Allow ChatView's own lightweight scroll-follow DragGesture to coexist
            // (as EdgeSwipeBack does) so it does not block this pan from beginning
            // and cleanly receives its own onEnded.
            return true
        }

        @objc private func handlePan(_ g: UIPanGestureRecognizer) {
            guard let view = g.view else { return }
            switch g.state {
            case .began:
                let startY = anchor.map { g.location(in: $0).y } ?? 0
                // Zero out UIKit's pan hysteresis so the bubble starts gliding from 0pt.
                g.setTranslation(.zero, in: view)
                parent?.onBegan(startY)
            case .changed:
                parent?.onChanged(g.translation(in: view).x)
            case .ended:
                parent?.onEnded()
            case .cancelled, .failed:
                parent?.onCancelled()
            default:
                break
            }
        }
    }
}
