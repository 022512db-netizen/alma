// Alma herself: the line-art character, animated (breathing, blinking,
// glances, hair that swings when she moves her head). The animation is a
// WebGL page in the bundle's Mascot folder; this hosts it and tells it
// what the conversation is doing.

import SwiftUI
import WebKit

enum MascotMood: String {
    case idle, listen, think, speak, happy
}

struct MascotView: UIViewRepresentable {
    var mood: MascotMood
    /// Bumped once per streamed chunk while she speaks; each bump opens
    /// her mouth for a syllable.
    var pulse: Int = 0

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.setURLSchemeHandler(MascotFiles(), forURLScheme: MascotFiles.scheme)
        let web = WKWebView(frame: .zero, configuration: config)
        web.isOpaque = false
        web.backgroundColor = .clear
        web.scrollView.backgroundColor = .clear
        web.scrollView.isScrollEnabled = false
        web.scrollView.bounces = false
        web.scrollView.contentInsetAdjustmentBehavior = .never
        web.isAccessibilityElement = true
        web.accessibilityLabel = "Alma"
        if let url = URL(string: "\(MascotFiles.scheme)://alma/index.html?embed&bust") {
            web.load(URLRequest(url: url))
        }
        context.coordinator.web = web
        context.coordinator.apply(mood: mood, pulse: pulse)
        return web
    }

    func updateUIView(_ web: WKWebView, context: Context) {
        context.coordinator.apply(mood: mood, pulse: pulse)
    }

    @MainActor final class Coordinator {
        weak var web: WKWebView?
        private var mood: MascotMood?
        private var pulse = 0

        func apply(mood: MascotMood, pulse: Int) {
            guard let web else { return }
            if mood != self.mood {
                self.mood = mood
                // Kept on window too: the page may still be loading its art,
                // and picks the mood up when it is ready.
                web.evaluateJavaScript("window.__mood='\(mood.rawValue)';window.alma&&window.alma.setMood('\(mood.rawValue)')", completionHandler: nil)
            }
            if pulse != self.pulse {
                self.pulse = pulse
                web.evaluateJavaScript("window.alma&&window.alma.pulse()", completionHandler: nil)
            }
        }
    }
}

/// Serves the Mascot folder under its own scheme, so the page and its
/// images share an origin (WebGL refuses art it may not read, and fetch
/// does not work on file URLs).
final class MascotFiles: NSObject, WKURLSchemeHandler {
    static let scheme = "alma-mascot"

    private static let types = ["html": "text/html", "png": "image/png", "json": "application/json"]

    func webView(_ webView: WKWebView, start task: any WKURLSchemeTask) {
        guard let url = task.request.url,
              let dir = Bundle.main.url(forResource: "Mascot", withExtension: nil) else {
            task.didFailWithError(URLError(.fileDoesNotExist))
            return
        }
        // Only a plain name inside the folder.
        let file = dir.appendingPathComponent(url.lastPathComponent)
        guard let data = try? Data(contentsOf: file),
              let response = HTTPURLResponse(url: url, statusCode: 200, httpVersion: "HTTP/1.1",
                                             headerFields: ["Content-Type": Self.types[file.pathExtension] ?? "application/octet-stream"]) else {
            task.didFailWithError(URLError(.fileDoesNotExist))
            return
        }
        task.didReceive(response)
        task.didReceive(data)
        task.didFinish()
    }

    func webView(_ webView: WKWebView, stop task: any WKURLSchemeTask) {}
}

/// Alma at the top of her conversation, the way a chat shows who you are
/// talking to: her face in a disc, her name under it. She acts out what
/// is going on (listening while you type, thinking while the Mac works,
/// talking while the reply streams in, pleased when it is done), and the
/// name tag says it in words while it lasts.
struct MascotBadge: View {
    /// nil while the conversation is still being opened.
    let model: ThreadModel?
    /// Shown in the tag instead of her name (the Routines page).
    var title: String?
    @State private var mood: MascotMood = .idle
    /// A reply just finished: she smiles for a moment.
    @State private var pleased = false
    /// Text arrived in the last moment (a pause in the stream is thinking).
    @State private var talking = false

    var body: some View {
        VStack(spacing: -4) {
            // No disc: she stands on the page as cut-out art, her collar
            // showing above the name tag and the shirt fading out under it.
            MascotView(mood: mood, pulse: model?.streamTick ?? 0)
                .frame(width: 84, height: 84)
                .mask(LinearGradient(stops: [.init(color: .black, location: 0.86), .init(color: .clear, location: 1)],
                                     startPoint: .top, endPoint: .bottom))
                .accessibilityHidden(true)
            Text(tag)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(Theme.Personal.ink)
                .contentTransition(.opacity)
                .padding(.horizontal, 10)
                .frame(height: 24)
                .personalGlass(Capsule(), shadow: false)
        }
        .accessibilityElement(children: .combine)
        .animation(.easeOut(duration: 0.2), value: tag)
        .onChange(of: target) { _, now in mood = now }
        .onAppear { mood = target }
        .task(id: model?.streamTick) {
            guard let model, model.isGenerating, lastPartIsText else { talking = false; return }
            talking = true
            try? await Task.sleep(for: .milliseconds(700))
            if !Task.isCancelled { talking = false }
        }
        .onChange(of: model?.isGenerating ?? false) { was, now in
            // Only a reply that came back; a failed turn is not a win.
            guard was, !now, let model, model.lastError == nil,
                  let last = model.messages.last, last.role == .assistant,
                  last.parts.contains(where: { $0.kind == .text }) else { return }
            pleased = true
            Task {
                try? await Task.sleep(for: .seconds(1.8))
                pleased = false
            }
        }
    }

    private var tag: String {
        if let title { return title }
        switch target {
        case .listen: return String(localized: "Listening")
        case .think: return String(localized: "Thinking…")
        default: return "Alma"
        }
    }

    private var target: MascotMood {
        guard let model, title == nil else { return .idle }
        if model.isGenerating { return talking ? .speak : .think }
        if pleased { return .happy }
        if model.composerFocused { return .listen }
        return .idle
    }

    private var lastPartIsText: Bool {
        guard let last = model?.messages.last, last.role == .assistant else { return false }
        return last.parts.last?.kind == .text
    }
}
