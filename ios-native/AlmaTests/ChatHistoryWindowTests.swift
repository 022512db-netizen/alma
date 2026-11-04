import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// A conversation of thousands of messages opened at launch: the lazy stack
/// realized rows to estimate the whole list's length before the first
/// frame, and the scene watchdog killed the app after 20s (1.68 202611041053).
/// The stack now holds a page of history before the newest exchange.
@MainActor
final class ChatHistoryWindowTests: XCTestCase {
    func testHistoryStartsAPageBeforeTheTail() {
        XCTAssertEqual(ChatView.historyStart(split: 10, rows: ChatView.historyPage), 0)
        XCTAssertEqual(ChatView.historyStart(split: 5000, rows: ChatView.historyPage), 5000 - ChatView.historyPage)
        XCTAssertEqual(ChatView.historyStart(split: 5000, rows: 2 * ChatView.historyPage), 5000 - 2 * ChatView.historyPage)
    }

    func testLongConversationLaysOutQuickly() throws {
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        let app = AppModel()
        let model = ThreadModel(threadId: "history-window-probe", app: app)
        let body = String(repeating: "Some words of a reply that wraps over several lines. ", count: 8)
        for i in 0..<4000 {
            let role = i % 2 == 0 ? "user" : "assistant"
            let json: JSONValue = .object(["type": .string("message_added"), "data": .object([
                "id": .string("m\(i)"),
                "message": .object(["role": .string(role), "parts": .array([.object(["type": .string("text"), "text": .string("\(i) " + body)])])]),
            ])])
            model.handle(try XCTUnwrap(ThreadEvent(json)))
        }
        XCTAssertEqual(model.messages.count, 4000)
        let window = UIWindow(windowScene: scene)
        let start = Date()
        window.rootViewController = UIHostingController(rootView: NavigationStack { ChatView(model: model) }.environment(app))
        window.makeKeyAndVisible()
        window.layoutIfNeeded()
        let elapsed = Date().timeIntervalSince(start)
        defer { window.isHidden = true }
        RunLoop.main.run(until: Date().addingTimeInterval(0.5))
        print("HISTORYWINDOW first layout \(elapsed)s")
        XCTAssertLessThan(elapsed, 3)
    }
}
