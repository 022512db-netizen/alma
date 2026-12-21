import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// With a chat open, other chats keep changing under it (a reply finishes,
/// a title is set, an agent works): each `thread_updated` writes the list.
/// The open chat's page must not be worked out again for each of them.
@MainActor
final class ChatPageListUpdateTests: XCTestCase {
    private func threadJSON(_ i: Int, title: String = "", at offset: Double = 0) -> JSONValue {
        let at = Date(timeIntervalSince1970: 1_800_000_000 - Double(i) * 60 + offset)
        return .object([
            "id": .string("t\(i)"),
            "title": .string(title.isEmpty ? "Chat number \(i)" : title),
            "createdAt": .string(at.ISO8601Format()),
            "updatedAt": .string(at.ISO8601Format()),
        ])
    }

    func testOtherChatsChangingDoesNotRedoTheOpenChat() throws {
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        let app = AppModel()
        app.devSeedThreads((0..<2000).compactMap { ChatThread(threadJSON($0)) }, workspaces: [])
        // Two other chats finished a reply while this one was open: the
        // back button shows their count, and reads the list for it.
        app.noteReplyEnded("t20")
        app.noteReplyEnded("t40")
        defer { app.markReplySeen("t20"); app.markReplySeen("t40") }
        let model = ThreadModel(threadId: "t3", app: app)
        for i in 0..<60 {
            let json: JSONValue = .object(["type": .string("message_added"), "data": .object([
                "id": .string("m\(i)"),
                "message": .object(["role": .string(i % 2 == 0 ? "user" : "assistant"),
                                    "parts": .array([.object(["type": .string("text"), "text": .string("\(i) a reply with some words in it")])])]),
            ])])
            model.handle(try XCTUnwrap(ThreadEvent(json)))
        }
        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIHostingController(rootView: NavigationStack { ChatView(model: model) }.environment(app))
        window.makeKeyAndVisible()
        window.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.8))
        defer { window.isHidden = true }

        let before = ChatViewStats.bodies
        var spent: Double = 0
        for k in 0..<10 {
            let e: JSONValue = .object(["type": .string("thread_updated"), "data": threadJSON(100 + k, title: "Renamed \(k)", at: 30)])
            let start = CACurrentMediaTime()
            app.handleForTesting(try XCTUnwrap(ThreadEvent(e)))
            // The update, the selector's second look, then the page's layout.
            RunLoop.main.run(until: Date().addingTimeInterval(0.001))
            RunLoop.main.run(until: Date().addingTimeInterval(0.001))
            window.layoutIfNeeded()
            spent += CACurrentMediaTime() - start
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        }
        let redone = ChatViewStats.bodies - before
        print(String(format: "CHATPAGE list updates: chat page worked out %d times over 10 updates, %.1fms", redone, spent * 1000))
        XCTAssertLessThanOrEqual(redone, 1, "the open chat's page was worked out again for other chats' updates")

        // A third chat's reply ends: that the back button must show.
        let shown = ChatViewStats.bodies
        app.noteReplyEnded("t60")
        defer { app.markReplySeen("t60") }
        RunLoop.main.run(until: Date().addingTimeInterval(0.2))
        window.layoutIfNeeded()
        XCTAssertGreaterThan(ChatViewStats.bodies, shown, "a new reply waiting elsewhere did not reach the chat page")
    }

    /// The selector tells its reader only when the answer changes.
    func testSelectorTellsOnlyWhenTheAnswerChanges() {
        let app = AppModel()
        app.devSeedThreads((0..<50).compactMap { ChatThread(threadJSON($0)) }, workspaces: [])
        let selector = ObservedSelector<String, Int>()
        func read() -> Int { selector("k") { app.threads.filter { $0.title.hasPrefix("Renamed") }.count } }
        XCTAssertEqual(read(), 0)
        final class Count: @unchecked Sendable { var n = 0 }
        let told = Count()
        func watch() { withObservationTracking { _ = read() } onChange: { told.n += 1 } }
        watch()
        // Another chat's update that leaves the answer as it was.
        app.handleForTesting(ThreadEvent(.object(["type": .string("thread_updated"), "data": threadJSON(7, at: 5)]))!)
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        XCTAssertEqual(told.n, 0)
        XCTAssertEqual(read(), 0)
        // One that changes it.
        app.handleForTesting(ThreadEvent(.object(["type": .string("thread_updated"), "data": threadJSON(8, title: "Renamed", at: 5)]))!)
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        XCTAssertEqual(told.n, 1)
        XCTAssertEqual(read(), 1)
    }
}
