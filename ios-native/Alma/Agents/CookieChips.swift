import SwiftUI
import UIKit
import WebKit

/// Chocolate Chips: pick the hard dark chips out of a cookie, gently, or
/// the chip snaps; melt what you saved over hot water and pour it into a
/// mould. The game is one page with its photographs
/// (`AgentGames/cookie/`, shared with Android), drawn in a web view; the
/// sheet's header shows its score and the app keeps its save.
struct CookieChips: View {
    /// The header's line under the title, from the page.
    @Binding var score: String
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        CookiePage(score: $score, dark: scheme == .dark)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Theme.Text.primary.opacity(0.04))
    }
}

/// The page itself. Drags that start on it are the game's, so they don't
/// pull the sheet down.
struct CookiePage: UIViewRepresentable {
    static let scheme = "alma-cookie"
    /// The dish, the box, the cookie being worked and a melt under way.
    static let saveKey = "agentGames.cookie.save"

    @Binding var score: String
    let dark: Bool

    func makeCoordinator() -> Coordinator { Coordinator(score: $score) }

    func makeUIView(context: Context) -> UIView {
        let config = WKWebViewConfiguration()
        config.setURLSchemeHandler(CookieFiles(), forURLScheme: Self.scheme)
        config.allowsInlineMediaPlayback = true
        config.mediaTypesRequiringUserActionForPlayback = []
        let content = WKUserContentController()
        content.add(WeakHandler(context.coordinator), name: "alma")
        content.addUserScript(Self.saveScript())
        config.userContentController = content

        let web = WKWebView(frame: .zero, configuration: config)
        web.navigationDelegate = context.coordinator
        web.isOpaque = false
        web.backgroundColor = .clear
        web.scrollView.backgroundColor = .clear
        web.scrollView.isScrollEnabled = false
        web.scrollView.bounces = false
        web.scrollView.contentInsetAdjustmentBehavior = .never
        web.allowsLinkPreview = false
        web.accessibilityIdentifier = "cookiePage"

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
        context.coordinator.dark = dark
        web.load(URLRequest(url: Self.url(dark: dark)))
        return box
    }

    func updateUIView(_ box: UIView, context: Context) {
        let c = context.coordinator
        guard c.dark != dark else { return }
        c.dark = dark
        c.web?.evaluateJavaScript("window.__setTheme && __setTheme('\(dark ? "dark" : "light")')")
    }

    static func dismantleUIView(_ box: UIView, coordinator: Coordinator) {
        coordinator.web?.configuration.userContentController.removeScriptMessageHandler(forName: "alma")
        // Stops its sound now, not when ARC gets to it.
        coordinator.web?.loadHTMLString("", baseURL: nil)
    }

    static func url(dark: Bool) -> URL {
        let lang = Bundle.main.preferredLocalizations.first ?? "en"
        var q = "lang=\(lang)&theme=\(dark ? "dark" : "light")"
        #if DEBUG
        // ALMA_DEV_COOKIE=fill: 40 chips in the dish, enough for any mould.
        if ProcessInfo.processInfo.environment["ALMA_DEV_COOKIE"]?.contains("fill") == true { q += "&dev=fill" }
        #endif
        return URL(string: "\(scheme)://game/index.html?\(q)")!
    }

    /// The save, handed over before the page's own script runs.
    static func saveScript() -> WKUserScript {
        let saved = UserDefaults.standard.string(forKey: saveKey) ?? "null"
        return WKUserScript(source: "window.__almaSave = \(jsonOrNull(saved));",
                            injectionTime: .atDocumentStart, forMainFrameOnly: true)
    }

    /// A stored save is passed on only if it is still a JSON object.
    static func jsonOrNull(_ s: String) -> String {
        guard let data = s.data(using: .utf8),
              (try? JSONSerialization.jsonObject(with: data)) is [String: Any] else { return "null" }
        return s
    }

    final class Coordinator: NSObject, WKNavigationDelegate, WKScriptMessageHandler {
        @Binding var score: String
        weak var web: WKWebView?
        var dark = false
        private var lastHaptic = Date.distantPast

        init(score: Binding<String>) { _score = score }

        /// The page's process died (memory pressure, a while in the
        /// background): the view would stay blank. Load it again from the
        /// newest save, not the one the view was made with.
        func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
            let content = webView.configuration.userContentController
            content.removeAllUserScripts()
            content.addUserScript(CookiePage.saveScript())
            webView.load(URLRequest(url: CookiePage.url(dark: dark)))
        }

        func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
            guard let m = message.body as? [String: Any], let t = m["t"] as? String else { return }
            switch t {
            case "score":
                if let text = m["text"] as? String, text != score { score = text }
            case "save":
                if let json = m["json"] as? String, json.count < 200_000 {
                    UserDefaults.standard.set(json, forKey: CookiePage.saveKey)
                }
            case "haptic":
                haptic((m["ms"] as? NSNumber)?.doubleValue ?? 10)
            default:
                break
            }
        }

        /// The page speaks in vibration lengths, as a browser would: a tick
        /// while working a chip loose, a knock when one comes out, the cookie
        /// creaking when a chip is forced, a crunch when one snaps in two.
        private func haptic(_ ms: Double) {
            let now = Date()
            if ms < 6, now.timeIntervalSince(lastHaptic) < 0.05 { return }
            lastHaptic = now
            switch ms {
            case ..<6: UIImpactFeedbackGenerator(style: .soft).impactOccurred(intensity: 0.5)
            case ..<12: UIImpactFeedbackGenerator(style: .light).impactOccurred()
            case ..<20: UIImpactFeedbackGenerator(style: .medium).impactOccurred(intensity: 0.8)
            default: UIImpactFeedbackGenerator(style: .rigid).impactOccurred()
            }
        }

        /// Nothing leaves the game's own files.
        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                     decisionHandler: @escaping @MainActor (WKNavigationActionPolicy) -> Void) {
            let s = action.request.url?.scheme
            decisionHandler(s == CookiePage.scheme || s == "about" ? .allow : .cancel)
        }

        /// A crashed page comes back by itself, from the last save.
        func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
            let saved = UserDefaults.standard.string(forKey: CookiePage.saveKey) ?? "null"
            let content = webView.configuration.userContentController
            content.removeAllUserScripts()
            content.addUserScript(WKUserScript(source: "window.__almaSave = \(CookiePage.jsonOrNull(saved));",
                                               injectionTime: .atDocumentStart, forMainFrameOnly: true))
            webView.load(URLRequest(url: CookiePage.url(dark: dark)))
        }
    }

    /// The content controller keeps its handler; this keeps it from keeping
    /// the coordinator (and the binding) alive after the sheet is gone.
    final class WeakHandler: NSObject, WKScriptMessageHandler {
        weak var target: WKScriptMessageHandler?
        init(_ target: WKScriptMessageHandler) { self.target = target }
        func userContentController(_ c: WKUserContentController, didReceive m: WKScriptMessage) {
            target?.userContentController(c, didReceive: m)
        }
    }
}

/// Serves `AgentGames/cookie/` (the page, `a/` photographs, `s/` sounds)
/// to the page under its own scheme.
final class CookieFiles: NSObject, WKURLSchemeHandler {
    private static let types = ["html": "text/html", "webp": "image/webp", "wav": "audio/wav", "json": "application/json"]

    func webView(_ webView: WKWebView, start task: any WKURLSchemeTask) {
        guard let url = task.request.url,
              let root = Bundle.main.resourceURL?.appendingPathComponent("AgentGames/cookie", isDirectory: true) else {
            task.didFailWithError(URLError(.fileDoesNotExist))
            return
        }
        // Only a file in the folder or one of its two subfolders.
        let parts = url.path.split(separator: "/").map(String.init)
        let ok = (parts.count == 1 || (parts.count == 2 && ["a", "s"].contains(parts[0])))
            && parts.allSatisfy { !$0.hasPrefix(".") }
        let file = parts.reduce(root) { $0.appendingPathComponent($1) }
        guard ok, let data = try? Data(contentsOf: file),
              let response = HTTPURLResponse(url: url, statusCode: 200, httpVersion: "HTTP/1.1",
                                             headerFields: ["Content-Type": Self.types[file.pathExtension] ?? "application/octet-stream",
                                                            "Content-Length": String(data.count)]) else {
            task.didFailWithError(URLError(.fileDoesNotExist))
            return
        }
        task.didReceive(response)
        task.didReceive(data)
        task.didFinish()
    }

    func webView(_ webView: WKWebView, stop task: any WKURLSchemeTask) {}
}
