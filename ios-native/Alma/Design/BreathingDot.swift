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
