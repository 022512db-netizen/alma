import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// A conversation of thousands of messages opened at launch must lay out
/// quickly and immediately materialize visible cells at the bottom without
/// hitting SwiftUI LazyVStack estimation stalls (1.68 202611041053).
@MainActor
final class ChatHistoryWindowTests: XCTestCase {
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

        let collectionView = Self.findCollectionView(in: window)
        XCTAssertNotNil(collectionView, "ChatView must be backed by ChatListCollectionView")
        XCTAssertEqual(collectionView?.numberOfItems(inSection: 0), 4000)
        XCTAssertGreaterThan(collectionView?.visibleCells.count ?? 0, 0, "4000-message chat must materialize visible cells at the bottom")
    }

    private static func findCollectionView(in root: UIView) -> ChatListCollectionView? {
        if let cv = root as? ChatListCollectionView { return cv }
        for sub in root.subviews {
            if let found = findCollectionView(in: sub) { return found }
        }
        return nil
    }
}
