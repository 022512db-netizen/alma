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
        XCTAssertEqual(ChatView.historyStart(split: 10, floor: nil), 0)
        XCTAssertEqual(ChatView.historyStart(split: 5000, floor: nil), 5000 - ChatView.historyPage)
        XCTAssertEqual(ChatView.historyStart(split: 5000, floor: 5000 - 2 * ChatView.historyPage), 5000 - 2 * ChatView.historyPage)
    }

    /// A page left up while a long agent session piled on held every row
    /// since it opened, and each streamed token laid all of them out again
    /// (X: @123xtv03k). Back at the end, the stack returns to a page.
    func testOutgrownFloorRewindsToAPage() {
        let page = ChatView.historyPage
        XCTAssertNil(ChatView.rewoundFloor(split: 500, floor: nil), "no floor yet: already a page")
        XCTAssertNil(ChatView.rewoundFloor(split: 500, floor: 500 - page), "a page: stays")
        XCTAssertNil(ChatView.rewoundFloor(split: 500, floor: 500 - ChatView.rewindAfter), "loaded earlier pages stay a while")
        XCTAssertEqual(ChatView.rewoundFloor(split: 5000, floor: 440), 5000 - page)
        XCTAssertEqual(ChatView.rewoundFloor(split: 5000, floor: 0), 5000 - page)
    }

    /// The per-render walks cover the rows the stack holds and a few before.
    func testWalksCoverOnlyTheHeldRows() throws {
        let rows = try (0..<1000).map { i in
            try XCTUnwrap(ChatMessage(.object(["id": .string("m\(i)"), "message": .object(["role": .string(i % 2 == 0 ? "user" : "assistant"), "parts": .array([])])])))
        }
        let walked = ChatView.walked(rows, from: 940)
        XCTAssertEqual(walked.first?.id, "m\(940 - ChatView.walkContext)")
        XCTAssertEqual(walked.last?.id, "m999")
        XCTAssertEqual(ChatView.walked(rows, from: 3).count, 1000)
        XCTAssertEqual(ChatView.walked(rows, from: 5000).count, ChatView.walkContext)
        XCTAssertTrue(ChatView.walked([], from: 0).isEmpty)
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
