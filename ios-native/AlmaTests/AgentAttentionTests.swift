import XCTest
@testable import Alma

/// The Agents list sorts like a to-do of attention (asuka0x109 on T3 Code,
/// 2026-11-08): Needs You cards, then the agents at work, then the rest.
@MainActor
final class AgentAttentionTests: XCTestCase {
    private static func snapshot(_ statuses: [(tab: String, ws: String, agent: String?, status: String)]) -> HerdrSnapshot {
        var tabs: [JSONValue] = [], panes: [JSONValue] = []
        for s in statuses {
            tabs.append(.object(["tab_id": .string(s.tab), "workspace_id": .string(s.ws), "agent_status": .string(s.status)]))
            var pane: [String: JSONValue] = ["pane_id": .string("p" + s.tab), "workspace_id": .string(s.ws), "tab_id": .string(s.tab), "agent_status": .string(s.status)]
            if let a = s.agent { pane["agent"] = .string(a) }
            panes.append(.object(pane))
        }
        return HerdrSnapshot(.object([
            "workspaces": .array([.object(["workspace_id": "w1", "label": "alma"]), .object(["workspace_id": "w2", "label": "herdr"])]),
            "tabs": .array(tabs), "panes": .array(panes),
        ]))
    }

    func testSplitsByAttention() {
        let snap = Self.snapshot([
            ("t1", "w1", "claude", "blocked"),
            ("t2", "w1", "codex", "working"),
            ("t3", "w1", "claude", "idle"),
            ("t4", "w2", nil, "working"), // a busy shell is no agent
            ("t5", "w2", "pi", "working"),
        ])
        let urgent = snap.panes.filter { $0.agentStatus == .blocked }
        let split = AgentAttention.split(snap, workspaces: snap.workspaces, sort: .herdr, urgent: urgent, pin: nil)
        XCTAssertEqual(split.working.map(\.id), ["t2", "t5"])
        XCTAssertEqual(split.settled.map(\.id), ["t3", "t4"])
    }

    func testTheOpenTabStaysWhereItWasOpened() {
        let snap = Self.snapshot([("t2", "w1", "codex", "done"), ("t3", "w1", "claude", "working")])
        let split = AgentAttention.split(snap, workspaces: snap.workspaces, sort: .herdr, urgent: [], pin: (tab: "t2", working: true))
        XCTAssertEqual(split.working.map(\.id), ["t2", "t3"])
        XCTAssertEqual(split.settled.map(\.id), [])
        let settledPin = AgentAttention.split(snap, workspaces: snap.workspaces, sort: .herdr, urgent: [], pin: (tab: "t3", working: false))
        XCTAssertEqual(settledPin.working.map(\.id), [])
        XCTAssertEqual(settledPin.settled.map(\.id), ["t2", "t3"])
    }
}
