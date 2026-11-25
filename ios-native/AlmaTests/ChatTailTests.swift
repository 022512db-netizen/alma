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

    /// ChatView takes the stamp set once per render and hands it to every
    /// row; this pins what that one walk yields.
    func testStampsOpenTheConversationAndFollowAQuietHalfHour() {
        func at(_ id: String, _ minutes: Int, _ role: MessageRole = .user) -> ChatMessage {
            let iso = ISO8601DateFormatter().string(from: Date(timeIntervalSince1970: 1_800_000_000 + Double(minutes) * 60))
            return ChatMessage(.object(["id": .string(id), "createdAt": .string(iso), "message": .object(["role": .string(role.rawValue), "parts": [["type": "text", "text": "hi"]]])]))!
        }
        let m = [at("a", 0), at("b", 5, .assistant), at("c", 40), at("d", 69, .assistant), at("e", 100)]
        XCTAssertEqual(PersonalStamp.stamped(m), ["a", "c", "e"])
        XCTAssertEqual(PersonalStamp.stamped([ChatMessage]()), [])
    }

    /// The personal conversation keeps its newest message on the composer
    /// after a send: no hold, so putting the keyboard away leaves no blank
    /// under it. Agent chats keep the held exchange.
    func testOnlyAgentChatsHoldTheSentExchange() {
        XCTAssertFalse(ChatView.holdsSentExchange(personal: true))
        XCTAssertTrue(ChatView.holdsSentExchange(personal: false))
    }
}
