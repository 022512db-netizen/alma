// Alma herself: the line-art character, animated (breathing, blinking,
// glances, hair that swings when she moves her head). The animation is a
// WebGL page in the bundle's Mascot folder; this hosts it and tells it
// what the conversation is doing.

import SwiftUI
import WebKit

enum MascotMood: String {
    case idle, listen, think, speak, happy
    // feelings, read from the conversation (MascotCue)
    case shy, angry, busy, relaxed, embarrassed, nervous, scared
}

/// What a line of the conversation makes her feel. Emoji are the strongest
/// signal (Alma uses them in her own replies); then words, Chinese and
/// English. Nil when nothing in it is about feelings.
enum MascotCue {
    private static let table: [(MascotMood, emoji: [String], words: [String])] = [
        (.shy, ["😳", "☺️", "🥰", "😊", "🙈", "💕", "❤️"],
         ["害羞", "脸红", "被夸", "爱你", "喜欢你", "好可爱", "真可爱", "你真好", "夸我", "真棒", "好厉害", "太厉害", "谢谢你", "辛苦了", "love you", "you're cute", "so cute", "thank you so much", "you're amazing", "good job", "well done"]),
        (.angry, ["😠", "😡", "🤬", "💢", "😤"],
         ["生气", "气死", "可恶", "滚", "闭嘴", "笨蛋", "蠢", "垃圾", "废物", "哼", "烦死", "你怎么又", "shut up", "stupid", "idiot", "useless", "angry", "wtf"]),
        (.embarrassed, ["😅", "🫣", "😓", "🙃", "😬"],
         ["尴尬", "抱歉", "对不起", "不好意思", "我搞错", "我弄错", "是我的错", "翻车", "失误", "说错了", "oops", "my bad", "sorry", "i apologize", "my mistake", "awkward"]),
        (.scared, ["😱", "😨", "😰", "👻", "💀"],
         ["害怕", "吓", "恐怖", "可怕", "鬼", "危险", "rm -rf", "格式化", "删库", "全部删除", "不可恢复", "无法恢复", "scary", "terrif", "dangerous", "irreversible", "can't be undone", "cannot be undone"]),
        (.nervous, ["😟", "😥", "🥺", "😖"],
         ["紧张", "着急", "急", "赶紧", "马上", "快点", "来不及", "截止", "deadline", "紧急", "千万别", "小心", "确认一下", "需要你确认", "urgent", "asap", "hurry", "nervous", "careful", "please confirm"]),
        (.relaxed, ["😌", "☕", "🍵", "🌙", "😴", "🛀", "🌿"],
         ["惬意", "放松", "休息", "慢慢来", "不急", "晚安", "睡吧", "周末", "喝茶", "咖啡", "躺平", "舒服", "悠闲", "relax", "chill", "take it easy", "good night", "weekend", "cozy"]),
        (.happy, ["😄", "😁", "🎉", "🥳", "✨", "👍", "✅", "😆", "🤩"],
         ["太好了", "哈哈", "开心", "高兴", "成功", "搞定", "完成了", "好耶", "棒", "恭喜", "nice", "great", "awesome", "yay", "done!", "congrat", "haha"]),
    ]

    static func feeling(in text: String) -> MascotMood? {
        guard !text.isEmpty else { return nil }
        let lower = text.lowercased()
        var best: (MascotMood, Int)?
        for (mood, emoji, words) in table {
            var score = 0
            for e in emoji where text.contains(e) { score += 3 }
            for w in words where lower.contains(w) { score += 2 }
            if score > 0, score > (best?.1 ?? 0) { best = (mood, score) }
        }
        return best?.0
    }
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
    /// A feeling she is showing for a moment: from what you just said, from
    /// what she is saying, or from how the turn ended.
    @State private var flash: MascotMood?
    @State private var flashTask: Task<Void, Never>?
    /// Text arrived in the last moment (a pause in the stream is thinking).
    @State private var talking = false
    /// The current turn has run a while with tools: she is hard at work.
    @State private var longRun = false
    /// Nothing has happened for a while: she settles in.
    @State private var lazing = false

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
            // What she is saying shows on her face while she says it.
            if let f = MascotCue.feeling(in: String(replyText.suffix(160))) { show(f, for: 3) }
            try? await Task.sleep(for: .milliseconds(700))
            if !Task.isCancelled { talking = false }
        }
        .task(id: model?.sendTick) {
            // What you just said: praise makes her shy, a snap makes her cross.
            guard let model, model.sendTick > 0,
                  let text = model.messages.last(where: { $0.role == .user })?.plainText,
                  let f = MascotCue.feeling(in: text) else { return }
            show(f == .happy ? .shy : f, for: 2.6)
        }
        .task(id: model?.isGenerating) {
            // A turn that keeps going with tools is work, not a pause to think.
            longRun = false
            guard model?.isGenerating == true else { return }
            try? await Task.sleep(for: .seconds(8))
            if !Task.isCancelled, ranTools { longRun = true }
        }
        .task(id: activity) {
            lazing = false
            try? await Task.sleep(for: .seconds(75))
            if !Task.isCancelled { lazing = true }
        }
        .onChange(of: model?.isGenerating ?? false) { was, now in
            guard was, !now, let model else { return }
            if model.lastError != nil { show(.embarrassed, for: 3); return }
            guard let last = model.messages.last, last.role == .assistant,
                  last.parts.contains(where: { $0.kind == .text }) else { return }
            // How the reply ends is how she feels about it; a plain good answer is a smile.
            let f = MascotCue.feeling(in: String(replyText.suffix(240))) ?? .happy
            show(f, for: f == .relaxed ? 6 : 2.4)
        }
    }

    private func show(_ feeling: MascotMood, for seconds: Double) {
        flashTask?.cancel()
        flash = feeling
        flashTask = Task {
            try? await Task.sleep(for: .seconds(seconds))
            if !Task.isCancelled { flash = nil }
        }
    }

    private var tag: String {
        if let title { return title }
        switch target {
        case .listen: return String(localized: "Listening")
        case .think: return String(localized: "Thinking…")
        case .busy: return String(localized: "Working…")
        case .nervous where awaitingApproval: return String(localized: "Needs your OK")
        default: return "Alma"
        }
    }

    private var target: MascotMood {
        guard let model, title == nil else { return .idle }
        // Waiting on you to approve something on the Mac is nerve-racking.
        if awaitingApproval { return .nervous }
        if let flash { return flash }
        if model.isGenerating { return talking ? .speak : longRun ? .busy : .think }
        if model.composerFocused { return .listen }
        return lazing ? .relaxed : .idle
    }

    private var activity: [Int] {
        [model?.streamTick ?? 0, model?.sendTick ?? 0, model?.composerFocused == true ? 1 : 0, model?.isGenerating == true ? 1 : 0]
    }

    private var lastReply: ChatMessage? {
        guard let last = model?.messages.last, last.role == .assistant else { return nil }
        return last
    }

    private var replyText: String {
        lastReply?.parts.filter { $0.kind == .text }.map(\.text).joined(separator: "\n") ?? ""
    }

    private var ranTools: Bool { lastReply?.parts.contains { $0.kind == .tool } ?? false }

    private var awaitingApproval: Bool {
        guard model?.isGenerating == true else { return false }
        return lastReply?.parts.contains { $0.kind == .tool && $0.state == "approval-requested" } ?? false
    }

    private var lastPartIsText: Bool {
        lastReply?.parts.last?.kind == .text
    }
}
