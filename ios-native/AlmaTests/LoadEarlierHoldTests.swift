import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// "Load earlier messages" in an agent chat. Reading back, the row the
/// reader was on has to stay where it was on screen while the page lands
/// above it, and the load must not take the app down: the hold it had
/// re-measured the part above with `onGeometryChange` and moved there with
/// `ScrollPosition.scrollTo(y:)`, each move made the lazy stack measure
/// again, and the loop pinned the main thread until the watchdog killed it.
@MainActor
final class LoadEarlierHoldTests: XCTestCase {
    /// A transcript of `total` rows, served as the Mac does: the latest 60,
    /// pages of 50 before a cursor, and the socket's streamed rows.
    private final class FakeBackend: Backend, @unchecked Sendable {
        let total: Int
        var requests: [String] = []
        /// Pages repeat the row past their end and one of their own rows,
        /// as an overlapping read can.
        var overlap = false
        private var sockets: [FakeSocket] = []
        init(total: Int) { self.total = total }

        static func item(_ i: Int) -> JSONValue {
            // Heights differ row to row, as real messages do.
            let words = String(repeating: "word ", count: 6 + (i * 37) % 90)
            return .object(["id": .string("i\(i)"), "kind": .string(i % 2 == 0 ? "user" : "assistant"), "text": .string("\(i) \(words)")])
        }

        private func page(_ range: Range<Int>, extra: [Int] = []) -> HTTPResponse {
            let items = (range.map(Self.item) + extra.map(Self.item))
            let json: JSONValue = .object(["page": .object([
                "items": .array(items), "start": .number(Double(range.lowerBound)), "end": .number(Double(range.upperBound)),
            ])])
            return HTTPResponse(status: 200, headers: [:], body: json.encoded())
        }

        var displayName: String { "fake" }
        var isEncrypted: Bool { true }
        func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
            requests.append(path)
            let q = URLComponents(string: path)?.queryItems ?? []
            func value(_ name: String) -> Int? { q.first { $0.name == name }?.value.flatMap(Int.init) }
            if let before = value("before") {
                let lo = max(0, before - 50)
                return page(lo..<before, extra: overlap ? [before, lo + 1] : [])
            }
            if let since = value("since") { return page(since..<since) }
            return page((total - 60)..<total)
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

        /// The Mac streams rows `range` to whoever follows.
        func stream(_ range: Range<Int>) {
            let json: JSONValue = .object(["type": .string("items"), "items": .array(range.map(Self.item)), "end": .number(Double(range.upperBound))])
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

    private var runs: [Task<Void, Never>] = []
    override func tearDown() async throws {
        runs.forEach { $0.cancel() }
        runs = []
    }

    /// Starts the model's loop and waits for the latest page and the socket.
    private func start(_ backend: FakeBackend) async throws -> AgentChatModel {
        let model = AgentChatModel(paneID: "p1")
        runs.append(Task { await model.run(backend) })
        await wait { model.items.count == 60 && backend.following }
        XCTAssertEqual(model.items.count, 60)
        XCTAssertTrue(backend.following)
        return model
    }

    private func wait(_ timeout: TimeInterval = 5, until done: () -> Bool) async {
        let limit = Date().addingTimeInterval(timeout)
        while !done(), Date() < limit { await spin(0.02) }
    }

    /// Waits on the main actor, letting its tasks and the frames run.
    private func spin(_ seconds: TimeInterval) async { try? await Task.sleep(for: .seconds(seconds)) }

    // MARK: - Model

    func testLoadEarlierPrependsEachRowOnceAndStreamedRowsJoinAtTheEnd() async throws {
        let backend = FakeBackend(total: 300)
        backend.overlap = true
        let model = try await start(backend)

        await model.loadOlder(backend)
        XCTAssertEqual(model.items.map(\.id), (190..<300).map { "i\($0)" }, "50 earlier rows land on top, each once, in order")
        XCTAssertEqual(model.olderCount, 50)
        await model.loadOlder(backend)
        XCTAssertEqual(model.items.first?.id, "i140")
        XCTAssertEqual(model.olderCount, 100)
        XCTAssertEqual(Set(model.items.map(\.id)).count, model.items.count, "no id twice")

        backend.stream(300..<302)
        await wait { model.items.count == 162 }
        XCTAssertEqual(model.items.suffix(2).map(\.id), ["i300", "i301"], "streamed rows join at the end")
        XCTAssertEqual(model.olderCount, 100, "the lazy boundary doesn't move")
    }

    // MARK: - On screen

    /// Where the anchor row is on screen, as UIKit has it now (what's
    /// drawn), not as SwiftUI last reported it.
    private final class Anchor {
        var id = ""
        var tracked: Set<String> = []
        var views: [String: UIView] = [:]
        var minY: CGFloat? {
            guard let view = views[id], view.window != nil else { return nil }
            return view.convert(CGPoint.zero, to: nil).y
        }
        /// Scrolls the way SwiftUI does, so its scroll state knows.
        var scrollTo: ((String) -> Void)?
    }

    /// The transcript's shape: one flat root lazy stack holding earlier and
    /// live rows (`flat: true`, matching `AgentChatView.transcript`), or an
    /// unanchored eager outer stack (`flat: false`) used to prove `PrependHold`
    /// itself actively shifts `contentOffset.y` when the OS doesn't.
    private struct Probe: View {
        let model: AgentChatModel
        let hold: PrependHold
        let anchor: Anchor
        var flat = true

        var body: some View {
            let split = min(model.olderCount, model.items.count)
            let older = AgentChatGroup.grouping(model.items[..<split])
            let live = AgentChatGroup.grouping(model.items[split...])
            let firstOlderID = older.first?.id
            ScrollViewReader { proxy in ScrollView {
                Group {
                    if flat {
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
                    } else {
                        VStack(alignment: .leading, spacing: 14) {
                            LazyVStack(alignment: .leading, spacing: 14) {
                                if model.hasOlder {
                                    Text("Load earlier messages").font(.footnote).frame(maxWidth: .infinity).padding(.vertical, 6)
                                }
                                ForEach(older) { row($0) }
                            }
                            VStack(alignment: .leading, spacing: 14) {
                                ForEach(live) { row($0) }
                            }
                            .holdsPlace(hold)
                        }
                    }
                }
                .environment(\.commandRuns, CommandRuns(model.items))
                .padding(.horizontal, 16)
                .background { ScrollViewFinder { hold.attach($0) } }
            }
            .chatScrollAnchor(following: false)
            .onAppear { anchor.scrollTo = { proxy.scrollTo($0, anchor: .center) } }
            }
        }

        private func row(_ group: AgentChatGroup, holdPlace: Bool = false) -> some View {
            AgentChatGroupView(group: group)
                .holdsPlace(hold, primary: false, when: holdPlace)
                .background(alignment: .top) {
                    if anchor.tracked.contains(group.id) { Mark(id: group.id, anchor: anchor).frame(height: 1) }
                }
                .alignmentGuide(.leading) { _ in 0 }
                .id(group.id)
        }
    }

    private struct Mark: UIViewRepresentable {
        let id: String
        let anchor: Anchor
        func makeUIView(context: Context) -> UIView {
            let v = UIView()
            anchor.views[id] = v
            return v
        }
        func updateUIView(_ v: UIView, context: Context) { anchor.views[id] = v }
    }

    private final class Done { var value = false }

    private struct Hosted {
        let window: UIWindow
        let scroll: UIScrollView
        let model: AgentChatModel
        let backend: FakeBackend
        let hold: PrependHold
        let anchor: Anchor
    }

    /// The chat on screen with row `n` of the latest page in the middle of
    /// the reading area.
    private func host(readingRow n: Int, flat: Bool = true, extraTracked: [String] = []) async throws -> Hosted {
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        let backend = FakeBackend(total: 300)
        let model = try await start(backend)
        let hold = PrependHold()
        let anchor = Anchor()
        anchor.id = "i\(n)"
        anchor.tracked = Set(["i\(n)"] + extraTracked)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIHostingController(rootView: Probe(model: model, hold: hold, anchor: anchor, flat: flat))
        window.makeKeyAndVisible()
        await spin(1.0)
        let scroll = try XCTUnwrap(Self.scrollView(in: window))
        try XCTUnwrap(anchor.scrollTo)(anchor.id)
        await spin(0.5)
        XCTAssertNotNil(anchor.minY, "the anchor row must be laid out")
        let maxY = scroll.contentSize.height - scroll.bounds.height + scroll.adjustedContentInset.bottom
        XCTAssertLessThan(scroll.contentOffset.y, maxY - 300, "the reader is back in the conversation, not at its end")
        return Hosted(window: window, scroll: scroll, model: model, backend: backend, hold: hold, anchor: anchor)
    }

    /// Loads one earlier page the way the chat does, sampling where the
    /// anchor row sits every frame until the hold lets go and a while after.
    /// Returns the largest distance it moved from `before`.
    private func loadEarlier(_ h: Hosted, holding: Bool, streamDuring: Range<Int>? = nil) async throws -> CGFloat {
        let before = try XCTUnwrap(h.anchor.minY)
        if holding { h.hold.hold() }
        var worst: CGFloat = 0
        var trace: [String] = ["holding=\(h.hold.isHolding) size=\(h.scroll.contentSize.height) off=\(h.scroll.contentOffset.y)"]
        func sample() {
            if let y = h.anchor.minY { worst = max(worst, abs(y - before)) }
            let line = "y=\(h.anchor.minY.map { Int($0 - before) } ?? -1) size=\(Int(h.scroll.contentSize.height)) off=\(Int(h.scroll.contentOffset.y)) fix=\(h.hold.corrections) older=\(h.model.olderCount) held=\(h.hold.isHolding)"
            if trace.last != line { trace.append(line) }
        }
        let done = Done()
        Task { await h.model.loadOlder(h.backend); done.value = true }
        if let streamDuring { h.backend.stream(streamDuring) }
        let limit = Date().addingTimeInterval(5)
        while !done.value, Date() < limit {
            await spin(0.016)
            sample()
        }
        XCTAssertTrue(done.value, "the load must finish")
        let end = Date().addingTimeInterval(1.6)
        while Date() < end {
            await spin(0.016)
            sample()
        }
        if worst >= 4 { print("TRACE", trace.joined(separator: "\nTRACE ")) }
        return worst
    }

    func testReadingBackTheRowOnScreenStaysPutWhile50EarlierLand() async throws {
        let h = try await host(readingRow: 270)
        defer { h.window.isHidden = true }

        let first = try await loadEarlier(h, holding: true, streamDuring: 300..<303)
        XCTAssertEqual(h.model.olderCount, 50)
        XCTAssertLessThan(first, 4, "the row read must stay within 4pt of where it was, every frame")
        XCTAssertEqual(h.model.items.last?.id, "i302", "rows streamed meanwhile join at the end")
        XCTAssertTrue(h.hold.isHolding, "the hold lasts until the reader drags or goes back to the end")

        // Again, with the earlier page already lazy above.
        let second = try await loadEarlier(h, holding: true)
        XCTAssertEqual(h.model.olderCount, 100)
        XCTAssertLessThan(second, 4)

        // Settled: nothing keeps moving (the old hold's loop never came to
        // rest).
        let size = h.scroll.contentSize, offset = h.scroll.contentOffset
        var changes = 0
        let end = Date().addingTimeInterval(1.0)
        while Date() < end {
            await spin(0.05)
            if h.scroll.contentSize != size || h.scroll.contentOffset != offset { changes += 1 }
        }
        XCTAssertEqual(changes, 0, "the page must come to rest")
    }

    /// Loading another earlier page while scrolled far up inside `olderGroups`
    /// attaches `PrependHold` to a mounted older row and holds it within 4pt.
    func testReadingInsideOlderGroupsStaysPutWhile50EarlierLand() async throws {
        let h = try await host(readingRow: 270, extraTracked: ["i150"])
        defer { h.window.isHidden = true }

        _ = try await loadEarlier(h, holding: true)
        _ = try await loadEarlier(h, holding: true)
        XCTAssertEqual(h.model.olderCount, 100)

        h.hold.end()
        h.anchor.id = "i150"
        try XCTUnwrap(h.anchor.scrollTo)("i150")
        await spin(0.6)
        try XCTUnwrap(h.anchor.scrollTo)("i150")
        await spin(0.6)
        XCTAssertNotNil(h.anchor.minY, "the older anchor row must be laid out")

        let moved = try await loadEarlier(h, holding: true, streamDuring: 300..<303)
        XCTAssertEqual(h.model.olderCount, 150)
        XCTAssertTrue(h.hold.isHolding, "hold must attach to a mounted older row")
        XCTAssertLessThan(moved, 4, "the older row read must stay within 4pt across a prepend (moved \(moved)pt)")
    }

    /// On an unanchored container (as on OS releases without lazy-stack
    /// prepend anchoring), `PrependHold` actively corrects a >200pt push-down
    /// to <4pt, while without it the row is pushed down.
    func testWithoutTheHoldTheRowIsPushedDown() async throws {
        let unheld = try await host(readingRow: 270, flat: false)
        defer { unheld.window.isHidden = true }
        let moved = try await loadEarlier(unheld, holding: false)
        XCTAssertGreaterThan(moved, 200)

        let held = try await host(readingRow: 270, flat: false)
        defer { held.window.isHidden = true }
        let heldMoved = try await loadEarlier(held, holding: true)
        XCTAssertLessThan(heldMoved, 4)
        XCTAssertGreaterThan(held.hold.corrections, 0)
    }

    /// Once let go (the reader dragged), the hold stops moving the offset.
    func testLetGoTheHoldNoLongerMoves() async throws {
        let h = try await host(readingRow: 270, flat: false)
        defer { h.window.isHidden = true }
        h.hold.hold()
        XCTAssertTrue(h.hold.isHolding)
        h.hold.end()
        XCTAssertFalse(h.hold.isHolding)
        let moved = try await loadEarlier(h, holding: false)
        XCTAssertEqual(h.hold.corrections, 0)
        XCTAssertGreaterThan(moved, 200)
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
