import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// yetone 2026-11-10: Alma's conversation sat on a spinner for a long time
/// on every open, with nothing shown while the Mac's answer was on its way
/// ("加载好久，而且没有离线数据吗"). The page now opens on the copy the
/// phone kept, and the Mac's answer settles it.
@MainActor
final class ThreadCacheTests: XCTestCase {
    private final class FakeBackend: Backend, @unchecked Sendable {
        var body: Data?
        var status = 200
        var gate: (() async -> Void)?
        var displayName: String { "fake" }
        var isEncrypted: Bool { true }
        func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
            if method == "GET", path.hasPrefix("/api/threads/") {
                await gate?()
                if let b = self.body { return HTTPResponse(status: status, headers: [:], body: b) }
                throw RelayError.notConnected
            }
            return HTTPResponse(status: 404, headers: [:], body: Data(#"{"error":"nope"}"#.utf8))
        }
        func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
            throw RelayError.notConnected
        }
        func socket(path: String) async throws -> any BackendSocket { throw RelayError.notConnected }
        func shutdown() async {}
    }

    private var dir: URL!
    private var tid = ""

    override func setUp() {
        super.setUp()
        dir = FileManager.default.temporaryDirectory.appendingPathComponent("thread-cache-\(UUID().uuidString)")
        tid = "cache-\(UUID().uuidString.prefix(8))"
    }

    override func tearDown() {
        try? FileManager.default.removeItem(at: dir)
        super.tearDown()
    }

    private func message(_ i: Int, _ role: String, _ text: String) -> [String: Any] {
        ["id": "\(tid)-m\(i)", "threadId": tid, "createdAt": "2026-11-10T05:00:0\(i % 10).000Z",
         "message": ["id": "m\(i)", "role": role, "parts": [["type": "text", "text": text, "state": "done"]]],
         "metadata": ["slotId": "\(tid)-m\(i)"]]
    }

    private func threadJSON(_ messages: [[String: Any]]) throws -> Data {
        let thread: [String: Any] = ["id": tid, "title": "Alma", "model": "p:m", "isGenerating": false, "isFavorited": false,
                                     "createdAt": "2026-11-03T18:31:49.267Z", "updatedAt": "2026-11-10T05:07:01.502Z",
                                     "metadata": ["activePath": messages.map { $0["id"]! }], "messages": messages]
        return try JSONSerialization.data(withJSONObject: thread)
    }

    private func settle(_ done: () -> Bool) async throws {
        for _ in 0..<100 where !done() { try await Task.sleep(for: .milliseconds(30)) }
        XCTAssertTrue(done())
    }

    func testRoundTripKeepsStreamedTextAndCapsTheTail() async throws {
        let cache = ThreadCache(dir: dir)
        let json = try JSONSerialization.jsonObject(with: threadJSON([]))
        let thread = try XCTUnwrap(ChatThread(JSONValue(any: json)))
        var messages: [ChatMessage] = []
        for i in 0..<(ThreadCache.messageLimit + 5) {
            messages.append(try XCTUnwrap(ChatMessage(JSONValue(any: message(i, i % 2 == 0 ? "assistant" : "user", "row \(i)")))))
        }
        // Text the phone streamed in after the row arrived, and a part cut off mid-stream.
        messages[messages.count - 1].parts[0].text = "streamed answer"
        messages[messages.count - 1].parts[0].state = "streaming"
        messages.append(ChatMessage(optimisticId: "optimistic-1", threadId: tid, text: "not yet sent", files: []))
        cache.save(thread: thread, messages: messages)
        try await settle { cache.conversation(tid) != nil }
        let back = try XCTUnwrap(cache.conversation(tid))
        XCTAssertEqual(back.thread.title, "Alma")
        XCTAssertEqual(back.messages.count, ThreadCache.messageLimit)
        XCTAssertEqual(back.messages.first?.id, "\(tid)-m5")
        XCTAssertEqual(back.messages.last?.parts.first?.text, "streamed answer")
        XCTAssertEqual(back.messages.last?.parts.first?.state, "done")
        XCTAssertEqual(back.messages.last?.role, .assistant)
        XCTAssertFalse(back.messages.contains { $0.isOptimistic })

        cache.save(threads: [thread], workspaces: [])
        try await settle { cache.list() != nil }
        XCTAssertEqual(cache.list()?.threads.map(\.id), [tid])
    }

    func testPageOpensOnTheCopyAndTheMacSettlesIt() async throws {
        let cache = ThreadCache(dir: dir)
        let old = [message(0, "user", "hi"), message(1, "assistant", "hello"), message(2, "user", "deleted on the Mac since")]
        let oldThread = try XCTUnwrap(ChatThread(JSONValue(any: try JSONSerialization.jsonObject(with: threadJSON(old)))))
        cache.save(thread: oldThread, messages: old.compactMap { ChatMessage(JSONValue(any: $0)) })
        try await settle { cache.conversation(tid) != nil }

        let backend = FakeBackend()
        // The Mac answers only when the test lets it.
        let (opened, release) = AsyncStream<Void>.makeStream()
        backend.gate = { for await _ in opened { break } }
        let fresh = [message(0, "user", "hi"), message(1, "assistant", "hello"), message(3, "user", "new"), message(4, "assistant", "newest")]
        backend.body = try threadJSON(fresh)

        let app = AppModel()
        app.threadCacheForTesting = cache
        app.useBackendForTesting(backend)
        let model = app.threadModel(for: tid)
        // On screen before the Mac has said anything.
        XCTAssertFalse(model.loaded)
        XCTAssertEqual(model.messages.map(\.id), old.map { $0["id"] as! String })
        XCTAssertEqual(model.title, "Alma")

        try await Task.sleep(for: .milliseconds(200))
        XCTAssertFalse(model.loaded)
        release.yield()
        try await settle { model.loaded }
        XCTAssertEqual(model.messages.map(\.id), fresh.map { $0["id"] as! String })
        // And the copy follows the Mac's answer.
        try await settle { cache.conversation(tid)?.messages.count == fresh.count }
    }

    /// Opening a chat never reads the file on the main thread
    /// (postmortem/378): a copy already in memory is on screen at once,
    /// one only on disk arrives a moment later, and the list warms the
    /// newest ones ahead.
    func testACopyOnlyOnDiskIsReadOffTheMainThread() async throws {
        let first = ThreadCache(dir: dir)
        let old = [message(0, "user", "hi"), message(1, "assistant", "hello")]
        let oldThread = try XCTUnwrap(ChatThread(JSONValue(any: try JSONSerialization.jsonObject(with: threadJSON(old)))))
        first.save(thread: oldThread, messages: old.compactMap { ChatMessage(JSONValue(any: $0)) })
        try await settle { first.cached(tid) != nil }

        // The same file in another folder: on disk, not in memory.
        let other = dir.appendingPathComponent("other", isDirectory: true)
        try FileManager.default.createDirectory(at: other, withIntermediateDirectories: true)
        let file = ThreadCache.threadFile(tid)
        try FileManager.default.copyItem(at: dir.appendingPathComponent(file), to: other.appendingPathComponent(file))
        let cache = ThreadCache(dir: other)
        XCTAssertNil(cache.cached(tid))

        let backend = FakeBackend()
        let (opened, release) = AsyncStream<Void>.makeStream()
        backend.gate = { for await _ in opened { break } }
        backend.body = try threadJSON(old)
        let app = AppModel()
        app.threadCacheForTesting = cache
        app.useBackendForTesting(backend)
        let model = app.threadModel(for: tid)
        XCTAssertTrue(model.messages.isEmpty, "the file is not read in the tap's frame")
        try await settle { model.messages.count == 2 }
        XCTAssertFalse(model.loaded)
        XCTAssertNotNil(cache.cached(tid))
        release.yield()
        try await settle { model.loaded }

        // Warming: another copy on disk only, read into memory ahead.
        let third = dir.appendingPathComponent("third", isDirectory: true)
        try FileManager.default.createDirectory(at: third, withIntermediateDirectories: true)
        try FileManager.default.copyItem(at: dir.appendingPathComponent(file), to: third.appendingPathComponent(file))
        let warm = ThreadCache(dir: third)
        XCTAssertNil(warm.cached(tid))
        warm.prewarm([tid])
        try await settle { warm.cached(tid) != nil }
        let loaded = await warm.load(tid)
        XCTAssertEqual(loaded?.messages.count, 2)
    }

    func testThreadGoneOnTheMacDropsTheCopy() async throws {
        let cache = ThreadCache(dir: dir)
        let old = [message(0, "user", "hi")]
        let oldThread = try XCTUnwrap(ChatThread(JSONValue(any: try JSONSerialization.jsonObject(with: threadJSON(old)))))
        cache.save(thread: oldThread, messages: old.compactMap { ChatMessage(JSONValue(any: $0)) })
        try await settle { cache.conversation(tid) != nil }

        let backend = FakeBackend()
        backend.status = 404
        backend.body = Data(#"{"error":"Thread not found"}"#.utf8)
        let app = AppModel()
        app.threadCacheForTesting = cache
        app.useBackendForTesting(backend)
        let model = app.threadModel(for: tid)
        XCTAssertEqual(model.messages.count, 1)
        try await settle { model.loadError != nil }
        XCTAssertTrue(model.messages.isEmpty)
        try await settle { cache.conversation(tid) == nil }
    }

    /// The page itself: rows on screen while the Mac has not answered, no
    /// spinner, and still rows once it has.
    func testChatShowsTheCopyBeforeTheMacAnswers() async throws {
        let cache = ThreadCache(dir: dir)
        let words = String(repeating: "上午你在这件事上耗了不少时间，下午的会议改到了三点。", count: 6)
        let old = (0..<30).map { message($0, $0 % 2 == 0 ? "user" : "assistant", $0 % 2 == 0 ? "第 \($0) 条" : words) }
        let oldThread = try XCTUnwrap(ChatThread(JSONValue(any: try JSONSerialization.jsonObject(with: threadJSON(old)))))
        cache.save(thread: oldThread, messages: old.compactMap { ChatMessage(JSONValue(any: $0)) })
        try await settle { cache.conversation(tid) != nil }

        let backend = FakeBackend()
        let (opened, release) = AsyncStream<Void>.makeStream()
        backend.gate = { for await _ in opened { break } }
        backend.body = try threadJSON(old + [message(30, "user", "new"), message(31, "assistant", words)])
        let app = AppModel()
        app.threadCacheForTesting = cache
        app.useBackendForTesting(backend)
        let model = app.threadModel(for: tid)

        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIHostingController(rootView: NavigationStack {
            ChatView(model: model).environment(\.personalChat, true).toolbar(.hidden, for: .navigationBar)
        }.environment(app))
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        try await Task.sleep(for: .seconds(2))
        XCTAssertFalse(model.loaded)
        let before = ink(window)
        print("THREADCACHE before ink=\(before)")
        XCTAssertGreaterThan(before, 0.02, "the cached page shows rows before the Mac answers")

        release.yield()
        try await settle { model.loaded }
        try await Task.sleep(for: .seconds(1))
        let after = ink(window)
        print("THREADCACHE after ink=\(after) messages=\(model.messages.count)")
        XCTAssertEqual(model.messages.count, 32)
        XCTAssertGreaterThan(after, 0.02)
    }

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
