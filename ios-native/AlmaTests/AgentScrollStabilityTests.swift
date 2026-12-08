import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// Regression suite for long-session scroll stability on iOS 27's
/// `HostingScrollView` (`AgentChatView.transcript`).
///
/// With the eager live tail (`VStack`) placed beside `LazyVStack` inside an
/// outer `VStack`, realizing rows below a tall heterogeneous reply inside
/// `olderGroups` shifted all unmeasured rows above it, trapping downward
/// flicks in a sawtooth snap-back loop and jumping visible text on live
/// appends at the bottom. Keeping every group as a direct child of one flat
/// root `LazyVStack` anchors `olderGroups` (`0pt` contentY drift), avoids
/// skewing estimated `contentSize` with a single 60-240 row child, and makes
/// every row directly jumpable via `ScrollViewReader`.
@MainActor
final class AgentScrollStabilityTests: XCTestCase {
    private final class TallSessionBackend: Backend, @unchecked Sendable {
        let total = 505
        private let pageSize = 60
        private var sockets: [FakeSocket] = []

        static func tallMarkdown() -> String {
            var lines: [String] = [
                "## 第一部分：状态同步与布局排查",
                "这一段是用于验证长回复滚动稳定性的合成文本，包含多级列表、引用块、行内代码与链接。",
            ]
            for i in 1...18 {
                lines.append("\(i). 检查阶段 `stage_\(i)` 中的 `contentOffset`、`contentSize` 与 `layoutPass_\(i)`，确认 [文档 \(i)](https://example.com/doc/\(i)) 的约束一致。")
                lines.append("   - 子项 `sub_\(i)_a`：当下方折叠工具行进入视口时，上方未测量行的估算高度不应推动当前可见文本发生回弹。")
                lines.append("   - 子项 `sub_\(i)_b`：对比 `flatLazy` 与嵌套容器在连续快速滑动与后台追加时的坐标变化。")
            }
            lines.append("## 第二部分：边界条件清单")
            lines.append("> 只有在单层扁平懒加载容器中，已挂载长消息的纵向坐标才能在下方新行进入时保持不动，同时维持准确的总高度估算。")
            for i in 1...10 {
                lines.append("- 验证条目 `case_\(i)`：覆盖 `loadOlder`、`railJump`、后台追加与短会话顶部对齐，保证行内标记 `tok_\(i)` 正常换行。")
            }
            return lines.joined(separator: "\n")
        }

        static func item(_ i: Int) -> JSONValue {
            if i == 232 {
                return .object([
                    "id": .string("m232"),
                    "kind": .string("assistant"),
                    "text": .string(tallMarkdown()),
                ])
            }
            let userTurnIndices: Set<Int> = [3, 40, 42, 110, 199, 233, 271, 490]
            if userTurnIndices.contains(i) {
                return .object([
                    "id": .string("u\(i)"),
                    "kind": .string("user"),
                    "text": .string("Turn prompt #\(i): please verify scroll stability across section \(i)."),
                ])
            }
            if i % 3 == 0 {
                return .object([
                    "id": .string("m\(i)"),
                    "kind": .string("tool"),
                    "tool": .object([
                        "name": .string("Bash"),
                        "summary": .string("check step \(i)"),
                        "done": .bool(true),
                    ]),
                ])
            }
            let repeatCount = 4 + (i * 29) % 45
            let body = String(repeating: "合成回复片段 ", count: repeatCount)
            return .object([
                "id": .string("m\(i)"),
                "kind": .string("assistant"),
                "text": .string("Row \(i): \(body)"),
            ])
        }

        private func page(_ range: Range<Int>) -> HTTPResponse {
            let json: JSONValue = .object(["page": .object([
                "items": .array(range.map(Self.item)),
                "start": .number(Double(range.lowerBound)),
                "end": .number(Double(range.upperBound)),
            ])])
            return HTTPResponse(status: 200, headers: [:], body: json.encoded())
        }

        var displayName: String { "tall-fake" }
        var isEncrypted: Bool { true }
        func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
            if path.hasPrefix("/api/herdr/chat/turns") {
                return HTTPResponse(status: 200, headers: [:], body: JSONValue.object(["turns": .array([])]).encoded())
            }
            let q = URLComponents(string: path)?.queryItems ?? []
            func val(_ name: String) -> Int? { q.first { $0.name == name }?.value.flatMap(Int.init) }
            if let before = val("before") {
                let lim = val("limit") ?? pageSize
                let lo = max(0, before - lim)
                return page(lo..<before)
            }
            if let since = val("since") { return page(since..<since) }
            return page((total - pageSize)..<total)
        }
        func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
            throw RelayError.notConnected
        }
        func socket(path: String) async throws -> any BackendSocket {
            let s = FakeSocket()
            sockets.append(s)
            return s
        }
        func shutdown() async {}

        func appendLive(_ items: [JSONValue], end: Int) {
            let json: JSONValue = .object(["type": .string("items"), "items": .array(items), "end": .number(Double(end))])
            let text = String(decoding: json.encoded(), as: UTF8.self)
            for s in sockets { s.continuation.yield(.text(text)) }
        }

        var following: Bool { !sockets.isEmpty }
    }

    private final class FakeSocket: BackendSocket, @unchecked Sendable {
        let messages: AsyncStream<SocketMessage>
        let continuation: AsyncStream<SocketMessage>.Continuation
        init() { (messages, continuation) = AsyncStream.makeStream() }
        func send(text: String) async throws {}
        func close() async { continuation.finish() }
    }

    @MainActor
    private final class RefBox {
        var trackedIDs: Set<String> = []
        var views: [String: UIView] = [:]
        var scrollTo: ((String, UnitPoint) -> Void)?

        func contentY(_ id: String, in scroll: UIScrollView) -> CGFloat? {
            guard let v = views[id], v.window != nil, v.isDescendant(of: scroll) else { return nil }
            return v.convert(CGPoint.zero, to: scroll).y
        }

        func screenY(_ id: String) -> CGFloat? {
            guard let v = views[id], v.window != nil else { return nil }
            return v.convert(CGPoint.zero, to: nil).y
        }
    }

    private struct Marker: UIViewRepresentable {
        let id: String
        let box: RefBox
        func makeUIView(context: Context) -> UIView {
            let v = UIView()
            v.isUserInteractionEnabled = false
            box.views[id] = v
            return v
        }
        func updateUIView(_ v: UIView, context: Context) { box.views[id] = v }
    }

    private struct FlatLazyTranscript: View {
        let model: AgentChatModel
        let hold: PrependHold
        let box: RefBox
        var following: Bool

        var body: some View {
            let split = min(model.olderCount, model.items.count)
            let older = AgentChatGroup.grouping(model.items[..<split])
            let live = AgentChatGroup.grouping(model.items[split...])
            let firstOlderID = older.first?.id
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 14) {
                        if model.hasOlder {
                            Text("Load earlier messages").font(.footnote).frame(maxWidth: .infinity).padding(.vertical, 6)
                        }
                        ForEach(older) { group in
                            row(group, holdPlace: !(group.isSteps && group.id == firstOlderID))
                        }
                        ForEach(live) { group in
                            row(group, holdPlace: true)
                        }
                    }
                    .environment(\.commandRuns, CommandRuns(model.items))
                    .padding(.horizontal, 16)
                    .padding(.top, 12)
                    .padding(.bottom, 11)
                    .overlay(alignment: .bottom) { Color.clear.frame(height: 1).id("bottom") }
                    .background { ScrollViewFinder { hold.attach($0) } }
                }
                .chatScrollAnchor(following: following)
                .onAppear { box.scrollTo = { proxy.scrollTo($0, anchor: $1) } }
            }
        }

        private func row(_ group: AgentChatGroup, holdPlace: Bool) -> some View {
            AgentChatGroupView(group: group)
                .holdsPlace(hold, primary: false, when: holdPlace)
                .background(alignment: .top) {
                    if box.trackedIDs.contains(group.id) {
                        Marker(id: group.id, box: box).frame(height: 1)
                    }
                }
                .alignmentGuide(.leading) { _ in 0 }
                .id(group.id)
        }
    }

    private var runs: [Task<Void, Never>] = []
    override func tearDown() async throws {
        runs.forEach { $0.cancel() }
        runs = []
    }

    private func spin(_ seconds: TimeInterval) async { try? await Task.sleep(for: .seconds(seconds)) }

    private func wait(_ timeout: TimeInterval = 5, until done: () -> Bool) async {
        let limit = Date().addingTimeInterval(timeout)
        while !done(), Date() < limit { await spin(0.02) }
    }

    private func hostSession(loadAllOlder: Bool, following: Bool, tracked: Set<String>) async throws -> (window: UIWindow, scroll: UIScrollView, model: AgentChatModel, backend: TallSessionBackend, hold: PrependHold, box: RefBox) {
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        let backend = TallSessionBackend()
        let model = AgentChatModel(paneID: "p-scroll")
        runs.append(Task { await model.run(backend) })
        await wait { model.items.count == 60 && backend.following }
        XCTAssertEqual(model.items.count, 60)

        let hold = PrependHold()
        let box = RefBox()
        box.trackedIDs = tracked
        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIHostingController(rootView: FlatLazyTranscript(model: model, hold: hold, box: box, following: following))
        window.makeKeyAndVisible()
        await spin(0.6)

        if loadAllOlder {
            while model.hasOlder {
                await model.loadOlder(backend, limit: 60)
            }
            XCTAssertEqual(model.items.count, 505)
            XCTAssertEqual(model.olderCount, 445)
            await spin(0.6)
        }

        let scroll = try XCTUnwrap(Self.scrollView(in: window))
        return (window, scroll, model, backend, hold, box)
    }

    /// Opening a 60-item session with `following == true` lands at the bottom
    /// with the latest message visible (never blank), and live appends stay at
    /// the bottom.
    func testOpenAtEndAndFollowLiveAppends() async throws {
        let h = try await hostSession(loadAllOlder: false, following: true, tracked: ["m504", "live509"])
        defer { h.window.isHidden = true }

        let y504 = try XCTUnwrap(h.box.screenY("m504"), "latest item m504 must be visible on open")
        XCTAssertGreaterThan(y504, 0)
        XCTAssertLessThan(y504, h.window.bounds.height)

        for step in 0..<5 {
            let idx = 505 + step
            let item: JSONValue = .object(["id": .string("live\(idx)"), "kind": .string("assistant"), "text": .string("Streamed reply #\(idx)")])
            h.backend.appendLive([item], end: idx + 1)
            await spin(0.08)
        }
        await spin(0.4)
        let yLast = try XCTUnwrap(h.box.screenY("live509"), "streamed tail item must remain visible while following")
        XCTAssertGreaterThan(yLast, 0)
        XCTAssertLessThan(yLast, h.window.bounds.height)
    }

    /// Appending live items at the bottom while scrolled up inside `liveGroups`
    /// keeps the visible row rock-steady.
    func testLiveAppendWhileScrolledUpInLiveGroupsDoesNotJump() async throws {
        let h = try await hostSession(loadAllOlder: false, following: false, tracked: ["m460"])
        defer { h.window.isHidden = true }

        try XCTUnwrap(h.box.scrollTo)("m460", .top)
        await spin(0.5)
        let before = try XCTUnwrap(h.box.screenY("m460"), "m460 must be mounted")

        var worst: CGFloat = 0
        for step in 0..<5 {
            let idx = 505 + step
            let item: JSONValue = .object(["id": .string("live\(idx)"), "kind": .string("assistant"), "text": .string("Live tail \(idx) " + String(repeating: "token ", count: 25))])
            h.backend.appendLive([item], end: idx + 1)
            for _ in 0..<5 {
                await spin(0.02)
                if let now = h.box.screenY("m460") { worst = max(worst, abs(now - before)) }
            }
        }
        XCTAssertLessThan(worst, 1.0, "live appends must not jump visible liveGroups row (drifted \(worst)pt)")
    }

    /// In a 505-item transcript, `contentSize.height` stays accurately bounded
    /// (not inflated to ~1M pt by a single 60-row `VStack` child), live appends
    /// while scrolled up at tall `m232` cause zero jump, scrolling down across
    /// `m232` produces zero `contentY` drift and zero snap-backs, and direct
    /// jumps from `u3` into `u490` work in one step.
    func testTallOlderReplyStaysAnchoredAndContentSizeStaysBounded() async throws {
        let h = try await hostSession(loadAllOlder: true, following: false, tracked: ["m232", "u233", "u490"])
        defer { h.window.isHidden = true }

        XCTAssertLessThan(h.scroll.contentSize.height, 100_000, "flat LazyVStack must not inflate estimated contentSize (got \(h.scroll.contentSize.height)pt)")

        // Put the bottom of tall m232 at the bottom of the viewport (u233 just below).
        try XCTUnwrap(h.box.scrollTo)("m232", .bottom)
        await spin(0.5)
        try XCTUnwrap(h.box.scrollTo)("m232", .bottom)
        await spin(0.5)

        let baselineContentY = try XCTUnwrap(h.box.contentY("m232", in: h.scroll), "m232 must be mounted")
        let baselineScreenY = try XCTUnwrap(h.box.screenY("m232"))

        // 1. Live appends arriving at the bottom while scrolled up at m232.
        var maxAppendScreenDrift: CGFloat = 0
        for step in 0..<5 {
            let idx = 505 + step
            let item: JSONValue = step % 2 == 0
                ? .object(["id": .string("live\(idx)"), "kind": .string("tool"), "tool": .object(["name": .string("Bash"), "summary": .string("live \(idx)"), "done": .bool(true)])])
                : .object(["id": .string("live\(idx)"), "kind": .string("assistant"), "text": .string("Live update #\(idx) " + String(repeating: "stream ", count: 30))])
            h.backend.appendLive([item], end: idx + 1)
            for _ in 0..<6 {
                await spin(0.02)
                if let sy = h.box.screenY("m232") {
                    maxAppendScreenDrift = max(maxAppendScreenDrift, abs(sy - baselineScreenY))
                }
            }
        }
        XCTAssertEqual(h.model.items.count, 510)
        XCTAssertLessThan(maxAppendScreenDrift, 1.0, "live appends must not jump visible olderGroups text (drifted \(maxAppendScreenDrift)pt)")

        // 2. Step downward through m232 and the heterogeneous rows below it.
        h.scroll.delegate?.scrollViewWillBeginDragging?(h.scroll)
        let startOffset = h.scroll.contentOffset.y
        var maxContentDrift: CGFloat = 0
        var lastScreenY = try XCTUnwrap(h.box.screenY("m232"))
        var snapBacks = 0
        for step in 1...24 {
            let target = min(startOffset + CGFloat(step) * 95, max(0, h.scroll.contentSize.height - h.scroll.bounds.height))
            h.scroll.setContentOffset(CGPoint(x: 0, y: target), animated: false)
            h.scroll.layoutIfNeeded()
            await spin(0.03)
            if let cy = h.box.contentY("m232", in: h.scroll) {
                maxContentDrift = max(maxContentDrift, abs(cy - baselineContentY))
            }
            if let sy = h.box.screenY("m232") {
                if sy > lastScreenY + 1.0 { snapBacks += 1 }
                lastScreenY = sy
            }
        }
        XCTAssertGreaterThan(h.scroll.contentOffset.y - startOffset, 1_500, "downward scroll must actually advance past m232")
        XCTAssertLessThan(maxContentDrift, 1.0, "m232 contentY must not drift when rows below realize (max=\(maxContentDrift)pt)")
        XCTAssertEqual(snapBacks, 0, "m232 must never snap back downward while scrolling down")

        // 3. Direct jump from the top of olderGroups to u490 inside liveGroups.
        try XCTUnwrap(h.box.scrollTo)("u3", .top)
        await spin(0.5)
        try XCTUnwrap(h.box.scrollTo)("u490", .top)
        await spin(0.5)
        try XCTUnwrap(h.box.scrollTo)("u490", .top)
        await spin(0.5)
        let u490Y = try XCTUnwrap(h.box.screenY("u490"), "u490 in liveGroups must resolve directly without a tail wrapper")
        XCTAssertGreaterThanOrEqual(u490Y, -20)
        XCTAssertLessThan(u490Y, h.window.bounds.height)
    }

    /// A short conversation with `following == true` stays aligned to the top
    /// of the viewport rather than floating at the bottom.
    func testShortConversationStaysTopAligned() async throws {
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        let model = AgentChatModel(paneID: "p-short")
        let pageJSON: JSONValue = .object(["page": .object([
            "items": .array([
                .object(["id": .string("s1"), "kind": .string("user"), "text": .string("Hello")]),
                .object(["id": .string("s2"), "kind": .string("assistant"), "text": .string("Hi there!")]),
            ]),
            "start": .number(0),
            "end": .number(2),
        ])])
        final class ShortBackend: Backend, @unchecked Sendable {
            let data: Data
            init(_ data: Data) { self.data = data }
            var displayName: String { "short" }
            var isEncrypted: Bool { true }
            func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
                if path.hasPrefix("/api/herdr/chat/turns") {
                    return HTTPResponse(status: 200, headers: [:], body: JSONValue.object(["turns": .array([])]).encoded())
                }
                return HTTPResponse(status: 200, headers: [:], body: data)
            }
            func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
                throw RelayError.notConnected
            }
            func socket(path: String) async throws -> any BackendSocket { FakeSocket() }
            func shutdown() async {}
        }
        let backend = ShortBackend(pageJSON.encoded())
        runs.append(Task { await model.run(backend) })
        await wait { model.items.count == 2 }

        let hold = PrependHold()
        let box = RefBox()
        box.trackedIDs = ["s1"]
        let window = UIWindow(windowScene: scene)
        defer { window.isHidden = true }
        window.rootViewController = UIHostingController(rootView: FlatLazyTranscript(model: model, hold: hold, box: box, following: true))
        window.makeKeyAndVisible()
        await spin(0.6)

        let topY = try XCTUnwrap(box.screenY("s1"))
        XCTAssertLessThan(topY, window.bounds.height * 0.35, "short conversation should sit at the top, got y=\(topY)")
    }

    private static func scrollView(in view: UIView) -> UIScrollView? {
        var best: UIScrollView?
        func walk(_ v: UIView) {
            if let s = v as? UIScrollView, !s.isHidden, s.window != nil,
               s.contentSize.height > (best?.contentSize.height ?? 0) { best = s }
            v.subviews.forEach(walk)
        }
        walk(view)
        return best
    }
}
