import SwiftUI
import UIKit
import WebKit

/// Firewood is shapiro500's own game, played where it lives: their page
/// (screen.toys/firewood) in a web view, nothing of it copied into Alma.
/// Links out of it (the author, more toys, the App Store) open outside.
struct FirewoodWeb: View {
    static let original = URL(string: "https://screen.toys/firewood/")!

    @State private var state = FirewoodPage.State.loading
    @State private var attempt = 0

    var body: some View {
        ZStack {
            FirewoodPage(attempt: attempt, state: $state)
                .opacity(state == .ready ? 1 : 0)
            switch state {
            case .loading:
                ProgressView()
                    .controlSize(.regular)
                    .tint(Theme.Text.secondary)
            case .failed:
                VStack(spacing: 10) {
                    Text("Couldn't load")
                        .font(.footnote)
                        .foregroundStyle(Theme.Text.secondary)
                    Button {
                        Haptics.selection()
                        state = .loading
                        attempt += 1
                    } label: {
                        Text("Try Again")
                            .font(.footnote.weight(.semibold))
                            .foregroundStyle(Theme.Text.primary)
                            .padding(.horizontal, 14)
                            .padding(.vertical, 7)
                            .background(Theme.Text.primary.opacity(0.07), in: Capsule())
                    }
                    .buttonStyle(.pressable)
                    .accessibilityIdentifier("firewoodRetry")
                }
            case .ready:
                EmptyView()
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Theme.Text.primary.opacity(0.04))
        .animation(.timingCurve(0.23, 1, 0.32, 1, duration: 0.2), value: state)
    }
}

/// The page itself. Drags that start on it are the game's (it turns the
/// round), so they don't pull the sheet down.
struct FirewoodPage: UIViewRepresentable {
    enum State { case loading, ready, failed }

    let attempt: Int
    @Binding var state: State

    func makeCoordinator() -> Coordinator { Coordinator(state: $state) }

    func makeUIView(context: Context) -> UIView {
        let config = WKWebViewConfiguration()
        config.allowsInlineMediaPlayback = true
        config.mediaTypesRequiringUserActionForPlayback = []
        let web = WKWebView(frame: .zero, configuration: config)
        web.navigationDelegate = context.coordinator
        web.uiDelegate = context.coordinator
        web.isOpaque = false
        web.backgroundColor = .clear
        web.scrollView.isScrollEnabled = false
        web.scrollView.bounces = false
        web.scrollView.contentInsetAdjustmentBehavior = .never
        web.allowsLinkPreview = false
        web.accessibilityIdentifier = "firewoodPage"

        let box = UIView()
        box.clipsToBounds = true
        box.addSubview(web)
        web.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            web.leadingAnchor.constraint(equalTo: box.leadingAnchor),
            web.trailingAnchor.constraint(equalTo: box.trailingAnchor),
            web.topAnchor.constraint(equalTo: box.topAnchor),
            web.bottomAnchor.constraint(equalTo: box.bottomAnchor),
        ])
        let hold = UIPanGestureRecognizer(target: nil, action: nil)
        hold.cancelsTouchesInView = false
        hold.delaysTouchesEnded = false
        box.addGestureRecognizer(hold)

        context.coordinator.web = web
        context.coordinator.load(attempt)
        return box
    }

    func updateUIView(_ box: UIView, context: Context) {
        context.coordinator.load(attempt)
    }

    static func dismantleUIView(_ box: UIView, coordinator: Coordinator) {
        coordinator.web?.stopLoading()
        // Stops its sound and frees the GL context now, not when ARC gets to it.
        coordinator.web?.loadHTMLString("", baseURL: nil)
    }

    final class Coordinator: NSObject, WKNavigationDelegate, WKUIDelegate {
        @Binding var state: State
        weak var web: WKWebView?
        private var loaded = -1

        init(state: Binding<State>) { _state = state }

        func load(_ attempt: Int) {
            guard attempt != loaded, let web else { return }
            loaded = attempt
            web.load(URLRequest(url: FirewoodWeb.original, cachePolicy: .useProtocolCachePolicy, timeoutInterval: 20))
        }

        /// The game's own page stays here; anything else opens outside.
        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                     decisionHandler: @escaping @MainActor (WKNavigationActionPolicy) -> Void) {
            guard let url = action.request.url else { return decisionHandler(.cancel) }
            let own = url.host == FirewoodWeb.original.host && url.path.hasPrefix("/firewood")
            if action.targetFrame?.isMainFrame == false || (own && action.navigationType != .linkActivated) {
                return decisionHandler(.allow)
            }
            if ["http", "https", "itms-apps"].contains(url.scheme ?? "") { UIApplication.shared.open(url) }
            decisionHandler(.cancel)
        }

        /// target=_blank: out to Safari or the App Store.
        func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration,
                     for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
            if let url = action.request.url { UIApplication.shared.open(url) }
            return nil
        }

        /// Shown as soon as its page is here: the page then counts its own
        /// 3D assets in (its window load waits for all of them).
        func webView(_ webView: WKWebView, didCommit navigation: WKNavigation!) {
            if webView.url?.host == FirewoodWeb.original.host { state = .ready }
        }

        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
            if (error as NSError).code == NSURLErrorCancelled { return }
            state = .failed
        }

        /// A crashed page comes back by itself.
        func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
            state = .loading
            webView.reload()
        }
    }
}
