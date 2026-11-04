import XCTest
@testable import Alma

/// The newest exchange lays out eagerly, so it must stay small however long
/// the run after the last message is (a goal working for dozens of turns hung
/// the launch past the watchdog when the whole run was eager).
final class ChatTailTests: XCTestCase {
    private func msgs(_ roles: [MessageRole]) -> [ChatMessage] {
        roles.enumerated().map { i, r in
            ChatMessage(.object(["id": .string("m\(i)"), "message": .object(["role": .string(r.rawValue), "parts": .array([])])]))!
        }
    }

    func testShortExchangeStartsAtTheLastUserMessage() {
        let m = msgs([.user, .assistant, .user, .assistant, .assistant])
        XCTAssertEqual(ChatView.tailStart(m), 2)
    }

    func testLongRunAfterOneMessageIsCapped() {
        let m = msgs([.user] + Array(repeating: .assistant, count: 500))
        XCTAssertEqual(m.count - ChatView.tailStart(m), ChatView.maxTailRows)
    }

    func testThreadWithNoUserMessageIsNotWhollyEager() {
        let m = msgs(Array(repeating: .assistant, count: 300))
        XCTAssertEqual(m.count - ChatView.tailStart(m), ChatView.maxTailRows)
        XCTAssertEqual(ChatView.tailStart(msgs([.assistant, .assistant])), 0)
        XCTAssertEqual(ChatView.tailStart([]), 0)
    }
}
