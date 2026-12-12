import SwiftUI
import UIKit

/// The chat list over Alma's conversation comes in from the left, the side
/// its button is on, and leaves back to it (Discord: 顺子). A stack push
/// always comes from the right, so for that one page the navigation
/// controller is handed a slide of ours: in from the leading edge, the
/// conversation easing a third of the way right under a dim, and out the
/// same way. A swipe in from the right edge takes the list away again,
/// following the finger; the stack's own swipes back (from the left, and
/// iOS 26's anywhere-on-the-page one) stand down while the list is on top,
/// as they would pull it the wrong way.
///
/// SwiftUI owns the navigation controller's delegate, so ours sits in
/// front of it and hands on everything but the list's transition.
struct LeadingPush: UIViewRepresentable {
    /// The page at the stack's first level comes from the leading edge;
    /// read at the push, as the path has it then.
    var firstIsLeading: () -> Bool

    func makeUIView(context: Context) -> Probe { Probe() }

    func updateUIView(_ view: Probe, context: Context) {
        view.firstIsLeading = firstIsLeading
        view.install()
    }

    final class Probe: UIView {
        var firstIsLeading: () -> Bool = { false }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            install()
        }

        func install() {
            guard window != nil else { return }
            var next: UIResponder? = self
            while let r = next, !(r is UINavigationController) { next = r.next }
            guard let nav = next as? UINavigationController else { return }
            Front.install(on: nav).firstIsLeading = firstIsLeading
        }
    }

    /// Is the page on top the one that came in from the leading edge?
    @MainActor static func leadingOnTop(_ nav: UINavigationController) -> Bool {
        guard let front = Front.of(nav), let page = front.leadingPage else { return false }
        return nav.topViewController === page
    }

    @MainActor final class Front: NSObject, UINavigationControllerDelegate, UIGestureRecognizerDelegate {
        private static var key: UInt8 = 0
        weak var nav: UINavigationController?
        /// SwiftUI's delegate, which gets everything this one doesn't take.
        nonisolated(unsafe) weak var inner: UINavigationControllerDelegate?
        var firstIsLeading: () -> Bool = { false }
        /// The list, while it is on the stack.
        weak var leadingPage: UIViewController?
        private var edge: UIScreenEdgePanGestureRecognizer?
        private var interaction: UIPercentDrivenInteractiveTransition?

        static func of(_ nav: UINavigationController) -> Front? {
            objc_getAssociatedObject(nav, &key) as? Front
        }

        static func install(on nav: UINavigationController) -> Front {
            let front: Front
            if let had = of(nav) {
                front = had
            } else {
                front = Front()
                front.nav = nav
                objc_setAssociatedObject(nav, &key, front, .OBJC_ASSOCIATION_RETAIN_NONATOMIC)
                let edge = UIScreenEdgePanGestureRecognizer(target: front, action: #selector(swipe(_:)))
                edge.edges = .right
                edge.delegate = front
                nav.view.addGestureRecognizer(edge)
                front.edge = edge
            }
            // SwiftUI may put its own back: step in front of it again.
            if nav.delegate !== front {
                front.inner = nav.delegate
                nav.delegate = front
            }
            return front
        }

        // MARK: Handing on

        nonisolated override func responds(to sel: Selector!) -> Bool {
            super.responds(to: sel) || (inner?.responds(to: sel) ?? false)
        }

        nonisolated override func forwardingTarget(for sel: Selector!) -> Any? {
            if let inner, inner.responds(to: sel) { return inner }
            return super.forwardingTarget(for: sel)
        }

        func navigationController(_ nav: UINavigationController, willShow vc: UIViewController, animated: Bool) {
            note(nav)
            inner?.navigationController?(nav, willShow: vc, animated: animated)
        }

        func navigationController(_ nav: UINavigationController, didShow vc: UIViewController, animated: Bool) {
            note(nav)
            inner?.navigationController?(nav, didShow: vc, animated: animated)
            standDown(nav)
        }

        func navigationController(_ nav: UINavigationController, animationControllerFor op: UINavigationController.Operation,
                                  from: UIViewController, to: UIViewController) -> UIViewControllerAnimatedTransitioning? {
            note(nav)
            if op == .push, to === leadingPage, nav.viewControllers.count == 2 { return Slide(presenting: true) }
            if op == .pop, from === leadingPage, nav.viewControllers.count == 1 { return Slide(presenting: false) }
            return inner?.navigationController?(nav, animationControllerFor: op, from: from, to: to)
        }

        func navigationController(_ nav: UINavigationController,
                                  interactionControllerFor animator: UIViewControllerAnimatedTransitioning) -> UIViewControllerInteractiveTransitioning? {
            if animator is Slide { return interaction }
            return inner?.navigationController?(nav, interactionControllerFor: animator)
        }

        /// Which page is the list: the first over the root while the path
        /// says so; kept while it is still on the stack (the path has
        /// already let go of it when it is popped).
        private func note(_ nav: UINavigationController) {
            let vcs = nav.viewControllers
            if vcs.count >= 2, firstIsLeading() { leadingPage = vcs[1] }
            if let page = leadingPage, !vcs.contains(where: { $0 === page }), nav.transitionCoordinator == nil { leadingPage = nil }
        }

        /// The stack's swipes back pull from the left; on the list they'd
        /// drag it the wrong way, so they wait until it is gone.
        private func standDown(_ nav: UINavigationController) {
            let on = nav.topViewController !== leadingPage || leadingPage == nil
            nav.interactivePopGestureRecognizer?.isEnabled = on
            if #available(iOS 26.0, *) { nav.interactiveContentPopGestureRecognizer?.isEnabled = on }
        }

        // MARK: The swipe from the right edge

        func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
            guard let nav, let page = leadingPage else { return false }
            return nav.topViewController === page && nav.transitionCoordinator == nil
        }

        @objc private func swipe(_ g: UIScreenEdgePanGestureRecognizer) {
            guard let view = g.view, let nav else { return }
            let width = max(view.bounds.width, 1)
            let progress = min(max(-g.translation(in: view).x / width, 0), 1)
            switch g.state {
            case .began:
                interaction = UIPercentDrivenInteractiveTransition()
                nav.popViewController(animated: true)
            case .changed:
                interaction?.update(progress)
            case .ended, .cancelled:
                let v = -g.velocity(in: view).x
                if g.state == .ended, v > 500 || (progress > 0.5 && v > -300) {
                    interaction?.finish()
                } else {
                    interaction?.cancel()
                }
                interaction = nil
            default:
                break
            }
        }
    }

    /// In from the left over the page under it, or back out to the left.
    @MainActor final class Slide: NSObject, UIViewControllerAnimatedTransitioning {
        let presenting: Bool
        private var running: UIViewImplicitlyAnimating?

        init(presenting: Bool) { self.presenting = presenting }

        func transitionDuration(using ctx: UIViewControllerContextTransitioning?) -> TimeInterval { 0.4 }

        func animateTransition(using ctx: UIViewControllerContextTransitioning) {
            interruptibleAnimator(using: ctx).startAnimation()
        }

        func interruptibleAnimator(using ctx: UIViewControllerContextTransitioning) -> UIViewImplicitlyAnimating {
            if let running { return running }
            let box = ctx.containerView
            guard let from = ctx.view(forKey: .from), let to = ctx.view(forKey: .to),
                  let toVC = ctx.viewController(forKey: .to) else {
                let none = UIViewPropertyAnimator(duration: 0, curve: .linear)
                none.addCompletion { _ in ctx.completeTransition(!ctx.transitionWasCancelled) }
                running = none
                return none
            }
            let width = box.bounds.width
            let presenting = self.presenting
            let list = presenting ? to : from
            let under = presenting ? from : to
            to.frame = ctx.finalFrame(for: toVC)
            if presenting { box.addSubview(to) } else { box.insertSubview(to, belowSubview: from) }
            let dim = UIView(frame: under.bounds)
            dim.backgroundColor = .black
            dim.isUserInteractionEnabled = false
            under.addSubview(dim)
            // A soft shadow off the list's edge, as a push casts one.
            list.layer.shadowColor = UIColor.black.cgColor
            list.layer.shadowOpacity = 0.12
            list.layer.shadowRadius = 10
            list.layer.shadowOffset = .zero

            let shown = { (on: Bool) in
                list.transform = on ? .identity : CGAffineTransform(translationX: -width, y: 0)
                under.transform = on ? CGAffineTransform(translationX: width * 0.3, y: 0) : .identity
                dim.alpha = on ? 0.1 : 0
            }
            shown(!presenting)
            let animator = UIViewPropertyAnimator(duration: transitionDuration(using: ctx), dampingRatio: 1) { shown(presenting) }
            animator.addCompletion { _ in
                list.transform = .identity
                under.transform = .identity
                list.layer.shadowOpacity = 0
                dim.removeFromSuperview()
                let done = !ctx.transitionWasCancelled
                if !done, presenting { to.removeFromSuperview() }
                ctx.completeTransition(done)
            }
            running = animator
            return animator
        }

        func animationEnded(_ transitionCompleted: Bool) { running = nil }
    }
}
