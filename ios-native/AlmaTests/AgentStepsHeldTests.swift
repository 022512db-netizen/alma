import XCTest
@testable import Alma

/// While a turn goes on, its steps groups keep their latest steps in view, so
/// the end of the chat doesn't fold and unfold with every call (Codex puts a
/// message between each call, and the conversation bounced while it worked).
final class AgentStepsHeldTests: XCTestCase {
    private func item(_ id: String, _ kind: HerdrChatItem.Kind, queued: Bool = false) -> HerdrChatItem {
        var j: [String: JSONValue] = ["id": .string(id), "kind": .string(kind.rawValue), "text": .string("t"), "queued": .bool(queued)]
        if kind == .tool { j["tool"] = .object(["id": .string("k" + id), "name": .string("exec_command"), "done": .bool(true), "input": .object([:])]) }
        return HerdrChatItem(.object(j))!
    }

    private var codexTurn: [HerdrChatItem] {
        [item("u0", .user), item("t0", .tool), item("a0", .assistant),
         item("u1", .user), item("a1", .assistant), item("t1", .tool), item("a2", .assistant),
         item("k2", .thinking), item("t2", .tool), item("u2", .user, queued: true), item("t3", .tool)]
    }

    func testTheTurnStillGoingKeepsEveryStepsGroup() {
        XCTAssertEqual(AgentChatGroup.held(codexTurn, working: true), ["t1", "k2", "t3"])
        XCTAssertEqual(AgentChatGroup.grouping(codexTurn).filter(\.isSteps).map(\.id), ["t0", "t1", "k2", "t3"])
    }

    func testNothingIsHeldOnceTheTurnEnds() {
        XCTAssertEqual(AgentChatGroup.held(codexTurn, working: false), [])
    }

    func testATurnWithoutStepsHoldsNothing() {
        XCTAssertEqual(AgentChatGroup.held([item("u", .user), item("a", .assistant)], working: true), [])
        XCTAssertEqual(AgentChatGroup.held([], working: true), [])
    }
}
