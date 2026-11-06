import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// yetone 2026-11-06, personal chat: "每次提交完消息就会全不见了". After a
/// send the whole conversation went blank until the reply arrived. The rows
/// were all there (in the model and on the Mac): the lazy stack's start
/// slid with the tail, it re-estimated its length by thousands of points,
/// and the pin to the bottom landed where it had realized no row.
@MainActor
final class ChatSendKeepsHistoryTests: XCTestCase {
    private final class FakeBackend: Backend, @unchecked Sendable {
        let body: Data
        init(body: Data) { self.body = body }
        var displayName: String { "fake" }
        var isEncrypted: Bool { true }
        func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
            if method == "GET", path.hasPrefix("/api/threads/") { return HTTPResponse(status: 200, headers: [:], body: self.body) }
            return HTTPResponse(status: 404, headers: [:], body: Data(#"{"error":"nope"}"#.utf8))
        }
        func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
            throw RelayError.notConnected
        }
        func socket(path: String) async throws -> any BackendSocket { throw RelayError.notConnected }
        func shutdown() async {}
    }

    /// Its own thread per test: a failed send's text waits in the outbox,
    /// and the next model of the same thread would restore it.
    private var tid = ""

    override func setUp() {
        super.setUp()
        tid = "send-keeps-history-\(UUID().uuidString.prefix(8))"
    }

    /// The incident's shape: hundreds of rows, and after the last user
    /// message a run of long assistant rows (routine reports), so the send
    /// moves the tail by many rows at once.
    private func threadJSON(count: Int = 509, run: Int = 8, tallEvery: Int? = nil) throws -> Data {
        let words = String(repeating: "上午你在这件事上耗了不少时间，下午的会议改到了三点。", count: 12)
        var messages: [[String: Any]] = []
        for i in 0..<count {
            let role = i >= count - run ? "assistant" : (i % 2 == 0 ? "user" : "assistant")
            var text = role == "user" ? "第 \(i) 条" : "\(i) " + words
            // The second shape: short replies, with now and then one many
            // screens long (a routine report) further up.
            if let tallEvery {
                text = role == "user" ? "第 \(i) 条" : (i % tallEvery == 1 && i < count - run ? "\(i) " + String(repeating: words, count: 8) : "\(i) 好的，记下了。")
            }
            messages.append(["id": "\(tid)--m\(i)", "threadId": tid, "message": ["id": "m\(i)", "role": role, "parts": [["type": "text", "text": text]]]])
        }
        let thread: [String: Any] = ["id": tid, "title": "Alma", "model": "p:m", "isGenerating": false, "isFavorited": false, "isIncognito": false,
                                     "createdAt": "2026-11-03T18:31:49.267Z", "updatedAt": "2026-11-06T05:07:01.502Z",
                                     "metadata": ["activePath": messages.map { $0["id"]! }], "messages": messages]
        return try JSONSerialization.data(withJSONObject: thread)
    }

    private func loadedModel(_ app: AppModel, tallEvery: Int? = nil, run: Int = 8) async throws -> ThreadModel {
        app.useBackendForTesting(FakeBackend(body: try threadJSON(run: run, tallEvery: tallEvery)))
        let model = app.threadModel(for: tid)
        for _ in 0..<100 where !model.loaded { try await Task.sleep(for: .milliseconds(100)) }
        XCTAssertTrue(model.loaded)
        XCTAssertEqual(model.messages.count, 509)
        return model
    }

    func testHistoryStartStaysPutAcrossASend() {
        // Loaded: the last user message is 8 rows before the end.
        let floor = ChatView.historyStart(split: 500, floor: nil)
        XCTAssertEqual(floor, 500 - ChatView.historyPage)
        // The send moves the tail to the new bubble; the stack keeps its rows.
        XCTAssertEqual(ChatView.historyStart(split: 509, floor: floor), floor)
        XCTAssertEqual(ChatView.historyStart(split: 520, floor: floor), floor)
        // A shorter list (an edit truncated it) never starts past its tail.
        XCTAssertEqual(ChatView.historyStart(split: 100, floor: floor), 100)
        XCTAssertEqual(ChatView.historyStart(split: 0, floor: floor), 0)
    }

    func testPersonalTailStartStaysPutAcrossASend() {
        func rows(_ roles: String) -> [ChatMessage] {
            roles.enumerated().compactMap { i, r in
                ChatMessage(.object(["id": .string("m\(i)"), "message": .object(["role": .string(r == "u" ? "user" : "assistant"), "parts": .array([])])]))
            }
        }
        let loaded = rows(String(repeating: "ua", count: 40) + "uaaa")
        let mark = ChatView.tailStart(loaded)
        XCTAssertEqual(mark, 80)
        // The send and its reply join the tail; its start stays.
        XCTAssertEqual(ChatView.heldTailStart(rows(String(repeating: "ua", count: 40) + "uaaau"), mark: mark), mark)
        XCTAssertEqual(ChatView.heldTailStart(rows(String(repeating: "ua", count: 40) + "uaaauaua"), mark: mark), mark)
        // Without a mark it moves to the new bubble.
        XCTAssertEqual(ChatView.heldTailStart(rows(String(repeating: "ua", count: 40) + "uaaau"), mark: nil), 84)
        // Outgrown: the tail's own start.
        let long = rows(String(repeating: "ua", count: 40) + "uaaa" + String(repeating: "ua", count: 20))
        XCTAssertEqual(ChatView.heldTailStart(long, mark: mark), ChatView.tailStart(long))
        // Cut short by an edit: never past the list.
        let short = rows(String(repeating: "ua", count: 30))
        XCTAssertEqual(ChatView.heldTailStart(short, mark: mark), ChatView.tailStart(short))
    }

    /// A send never takes a row away, and one that fails keeps them all
    /// (its own bubble stays for Retry).
    func testFailedSendKeepsEveryRow() async throws {
        let app = AppModel()
        let model = try await loadedModel(app)
        let before = model.messages.map(\.id)
        await model.send(text: "你好", files: [])
        XCTAssertNotNil(model.lastError, "no socket: the send fails")
        XCTAssertGreaterThanOrEqual(model.messages.count, before.count + 1)
        XCTAssertEqual(Array(model.messages.map(\.id).prefix(before.count)), before)
        XCTAssertEqual(model.messages.last?.role, .user)
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertGreaterThanOrEqual(model.messages.count, before.count + 1)
    }

    /// The page shows rows right after a send, before any reply event.
    func testPersonalChatShowsRowsAfterSend() async throws {
        try await showsRowsAfterSend(tallEvery: nil, run: 8)
    }

    /// yetone 2026-11-06, again after the fix above: "我提交消息还是会所有的
    /// 消息都消失，往上滑动一下它才出现". Short replies after the last user
    /// message, taller rows further up: the send moved the short ones into
    /// the lazy stack, which estimated them at the tall rows' average,
    /// grew by thousands of points and drew no row where the page sat
    /// (the real thread: content 29005 → 36292, blank until the reply).
    func testPersonalChatShowsRowsAfterSendPastTallRows() async throws {
        try await showsRowsAfterSend(tallEvery: 6, run: 3)
    }

    private func showsRowsAfterSend(tallEvery: Int?, run: Int) async throws {
        let app = AppModel()
        let model = try await loadedModel(app, tallEvery: tallEvery, run: run)
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIHostingController(rootView: NavigationStack {
            ChatView(model: model).environment(\.personalChat, true).toolbar(.hidden, for: .navigationBar)
        }.environment(app))
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        try await Task.sleep(for: .seconds(2))
        let before = ink(window)
        print("SENDKEEPS before ink=\(before)")
        XCTAssertGreaterThan(before, 0.02, "the loaded page shows rows")

        await model.send(text: "你好", files: [])
        // The page may take a moment to come back, never longer than this.
        for wait in [1200, 300, 1500] {
            try await Task.sleep(for: .milliseconds(wait))
            let now = ink(window)
            print("SENDKEEPS +\(wait)ms ink=\(now) messages=\(model.messages.count)")
            XCTAssertGreaterThan(now, 0.02, "blank page \(wait)ms after the send")
        }
    }

    /// Share of the reading area (between the top tenth and 70% down) that
    /// differs from the page's background: about 0 on a blank page.
    private func ink(_ window: UIWindow) -> Double {
        let img = UIGraphicsImageRenderer(bounds: window.bounds).image { _ in window.drawHierarchy(in: window.bounds, afterScreenUpdates: true) }
        guard let cg = img.cgImage, let data = cg.dataProvider?.data, let p = CFDataGetBytePtr(data) else { return 0 }
        let bpr = cg.bytesPerRow, bpp = cg.bitsPerPixel / 8, w = cg.width, bottom = cg.height * 7 / 10
        let edge = bpr * (cg.height / 2) + bpp * 2
        var diff = 0, total = 0
        for y in stride(from: cg.height / 10, to: bottom, by: 4) {
            for x in stride(from: 0, to: w, by: 4) {
                let o = bpr * y + bpp * x
                total += 1
                if (0..<3).reduce(0, { $0 + abs(Int(p[o + $1]) - Int(p[edge + $1])) }) > 30 { diff += 1 }
            }
        }
        return Double(diff) / Double(max(total, 1))
    }
}
