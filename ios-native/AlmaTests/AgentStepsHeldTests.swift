import XCTest
@testable import Alma

/// While a turn goes on, its last steps group keeps its latest steps in view,
/// so the end of the chat doesn't fold and unfold with every call (Codex puts
/// a message between each call, and the conversation bounced while it
/// worked); the turn's earlier groups fold to their line.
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

    func testTheTurnStillGoingKeepsOnlyItsLastStepsGroup() {
        XCTAssertEqual(AgentChatGroup.held(codexTurn, working: true), ["t3"])
        XCTAssertEqual(AgentChatGroup.grouping(codexTurn).filter(\.isSteps).map(\.id), ["t0", "t1", "k2", "t3"])
    }

    /// Contiguous thinking and tool calls fold into one unified steps group,
    /// while pure-thinking runs with no tools stay standalone thinking rows.
    func testThinkingAndToolsFoldIntoOneStepsGroup() {
        let turn = [item("u0", .user), item("k0", .thinking), item("t0", .tool), item("t1", .tool), item("k1", .thinking), item("t2", .tool), item("a0", .assistant), item("k2", .thinking), item("a1", .assistant)]
        let groups = AgentChatGroup.grouping(turn)
        XCTAssertEqual(groups.map(\.id), ["u0", "k0", "a0", "k2", "a1"])
        XCTAssertEqual(groups.filter(\.isSteps).map { $0.items.map(\.id) }, [["k0", "t0", "t1", "k1", "t2"]])
        XCTAssertFalse(groups.first(where: { $0.id == "k2" })!.isSteps)
    }

    func testNothingIsHeldOnceTheTurnEnds() {
        XCTAssertEqual(AgentChatGroup.held(codexTurn, working: false), [])
    }

    /// The pane turns working a moment before the message sent reaches the
    /// transcript. The turn before stays finished all along: its footer and
    /// its folded steps don't go and come back when the message lands.
    func testAMessageSentWhileIdleKeepsTheTurnBeforeFinished() {
        let done = [item("u0", .user), item("t0", .tool), item("a0", .assistant), item("t1", .tool)]
        let pending = HerdrChatItem(sending: "next")
        let finished = AgentTurnEnd.ends(done, working: false)
        XCTAssertEqual(Set(finished.keys), ["a0"])

        let picking = AgentChatGroup.turn(done, sending: [pending], opening: [pending.id])
        XCTAssertEqual(Set(AgentTurnEnd.ends(picking, working: true).keys), ["a0"])
        XCTAssertEqual(AgentChatGroup.held(picking, working: true), [])

        let landed = done + [item("u1", .user)]
        let after = AgentChatGroup.turn(landed, sending: [], opening: [pending.id])
        XCTAssertEqual(Set(AgentTurnEnd.ends(after, working: true).keys), ["a0"])
        XCTAssertEqual(AgentChatGroup.held(after, working: true), [])
    }

    /// Sent while the agent works, the message waits in its queue: the turn
    /// going on stays open.
    func testAMessageSentMidTurnLeavesTheTurnOpen() {
        let going = [item("u0", .user), item("t0", .tool), item("a0", .assistant), item("t1", .tool)]
        let pending = HerdrChatItem(sending: "next")
        let turn = AgentChatGroup.turn(going, sending: [pending], opening: [])
        XCTAssertEqual(AgentTurnEnd.ends(turn, working: true).count, 0)
        XCTAssertEqual(AgentChatGroup.held(turn, working: true), ["t1"])
    }

    func testATurnWithoutStepsHoldsNothing() {
        XCTAssertEqual(AgentChatGroup.held([item("u", .user), item("a", .assistant)], working: true), [])
        XCTAssertEqual(AgentChatGroup.held([], working: true), [])
    }
}
