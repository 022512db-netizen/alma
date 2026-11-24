import SwiftUI
import UIKit

/// A status dot that breathes on the render server. A SwiftUI
/// `repeatForever` animation re-renders the view 60–120 times a second for
/// as long as it is on screen; a row of "running" dots that stay up for
/// hours kept the phone busy (and warm) doing nothing. Core Animation runs
/// this one without waking the app.
struct BreathingDot: UIViewRepresentable {
    var color: Color
    var size: CGFloat
    var breathing: Bool
    /// Opacity at the bottom of a breath.
    var low: Float = 0.35

    func makeUIView(context: Context) -> DotView { DotView() }

    func updateUIView(_ view: DotView, context: Context) {
        view.backgroundColor = UIColor(Color(color.resolve(in: context.environment)))
        view.layer.cornerRadius = size / 2
        view.set(breathing: breathing, low: low)
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: DotView, context: Context) -> CGSize? {
        CGSize(width: size, height: size)
    }

    final class DotView: UIView {
        private var breathing = false
        private var low: Float = 0.35
        static let key = "breathe"

        func set(breathing: Bool, low: Float) {
            guard breathing != self.breathing || low != self.low else { return }
            self.breathing = breathing
            self.low = low
            sync()
        }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            sync()
        }

        private func sync() {
            layer.removeAnimation(forKey: Self.key)
            guard breathing, window != nil else { return }
            let a = CABasicAnimation(keyPath: "opacity")
            a.fromValue = 1
            a.toValue = low
            a.duration = 0.9
            a.autoreverses = true
            a.repeatCount = .infinity
            a.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
            a.isRemovedOnCompletion = false
            layer.add(a, forKey: Self.key)
        }

        #if DEBUG
        var isBreathing: Bool { layer.animation(forKey: Self.key) != nil }
        #endif
    }
}

/// A soft ring breathing out of a dot (an agent waiting on you), drawn by
/// Core Animation like `BreathingDot`. Not a SwiftUI `PhaseAnimator`: on
/// iOS 17.0–17.1 a hosting view torn down while one runs crashes the app
/// (the animator, told its animation went, starts the next phase on the
/// graph that is being destroyed: "Simultaneous accesses"). A navigation
/// bar rebuilds its title's hosting view when the phone turns, so the
/// waiting dot in an agent's title took the app down the moment the
/// computer's screen over it was turned sideways (Discord: jym).
struct PulseRing: UIViewRepresentable {
    var color: Color
    /// How far the ring grows, from the dot's size.
    var scale: CGFloat = 2.6
    /// The ring's opacity as it leaves the dot.
    var opacity: Float = 0.45
    var duration: Double = 1.6

    func makeUIView(context: Context) -> RingView { RingView() }

    func updateUIView(_ view: RingView, context: Context) {
        view.backgroundColor = UIColor(Color(color.resolve(in: context.environment)))
        view.set(scale: scale, opacity: opacity, duration: duration)
    }

    final class RingView: UIView {
        private var scale: CGFloat = 2.6
        private var opacity: Float = 0.45
        private var duration: Double = 1.6
        static let key = "pulse"

        override init(frame: CGRect) {
            super.init(frame: frame)
            isUserInteractionEnabled = false
            layer.opacity = 0
        }

        required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

        func set(scale: CGFloat, opacity: Float, duration: Double) {
            guard scale != self.scale || opacity != self.opacity || duration != self.duration else { return }
            self.scale = scale
            self.opacity = opacity
            self.duration = duration
            sync()
        }

        override func layoutSubviews() {
            super.layoutSubviews()
            layer.cornerRadius = min(bounds.width, bounds.height) / 2
        }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            sync()
        }

        private func sync() {
            layer.removeAnimation(forKey: Self.key)
            guard window != nil else { return }
            let grow = CABasicAnimation(keyPath: "transform.scale")
            grow.fromValue = 1
            grow.toValue = scale
            let fade = CABasicAnimation(keyPath: "opacity")
            fade.fromValue = opacity
            fade.toValue = 0
            let g = CAAnimationGroup()
            g.animations = [grow, fade]
            g.duration = duration
            g.repeatCount = .infinity
            g.timingFunction = CAMediaTimingFunction(name: .easeOut)
            g.isRemovedOnCompletion = false
            layer.add(g, forKey: Self.key)
        }

        #if DEBUG
        var isPulsing: Bool { layer.animation(forKey: Self.key) != nil }
        #endif
    }
}
