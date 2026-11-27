import XCTest
@testable import Alma

/// The Agents list sorts like a to-do of attention (asuka0x109 on T3 Code,
/// 2026-11-08): Needs You, then the agents at work, then the rest.
@MainActor
final class AgentAttentionTests: XCTestCase {
    private static func snapshot(_ statuses: [(tab: String, ws: String, agent: String?, status: String)]) -> HerdrSnapshot {
        var tabs: [JSONValue] = [], panes: [JSONValue] = []
        for s in statuses {
            tabs.append(.object(["tab_id": .string(s.tab), "workspace_id": .string(s.ws)]))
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

    /// The Mac corrects an omp pane herdr calls idle; the tab's roll-up keeps herdr's word.
    func testATabsStatusIsItsAgentPanes() {
        let snap = HerdrSnapshot(.object([
            "workspaces": .array([.object(["workspace_id": "w1", "label": "alma"])]),
            "tabs": .array([.object(["tab_id": "t1", "workspace_id": "w1", "agent_status": "idle"]),
                            .object(["tab_id": "t2", "workspace_id": "w1", "agent_status": "done"])]),
            "panes": .array([.object(["pane_id": "p1", "workspace_id": "w1", "tab_id": "t1", "agent": "omp", "agent_status": "working"]),
                             .object(["pane_id": "p2", "workspace_id": "w1", "tab_id": "t2"])]),
        ]))
        XCTAssertEqual(snap.status(of: snap.tabs[0]), .working)
        XCTAssertEqual(snap.status(of: snap.tabs[1]), .done, "no agent pane: the tab's own word")
        XCTAssertEqual(snap.tabs(in: snap.workspaces[0], sortedBy: .status).map(\.id), ["t2", "t1"])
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

    func testPinnedTabsLeaveWorkingAndSettled() {
        let snap = Self.snapshot([("t1", "w1", "codex", "working"), ("t2", "w1", "claude", "idle"), ("t3", "w2", "claude", "idle")])
        let split = AgentAttention.split(snap, workspaces: snap.workspaces, sort: .herdr, urgent: [], pin: nil, pinned: ["t1", "t3"])
        XCTAssertEqual(split.working.map(\.id), [])
        XCTAssertEqual(split.settled.map(\.id), ["t2"])
    }

    func testNeedsYouIsOneRowPerTab() {
        let snap = HerdrSnapshot(.object([
            "workspaces": .array([.object(["workspace_id": "w1", "label": "alma"])]),
            "tabs": .array([.object(["tab_id": "t1", "workspace_id": "w1"]), .object(["tab_id": "t2", "workspace_id": "w1"])]),
            "panes": .array([
                .object(["pane_id": "a", "workspace_id": "w1", "tab_id": "t1", "agent": "claude", "agent_status": "done"]),
                .object(["pane_id": "b", "workspace_id": "w1", "tab_id": "t2", "agent": "codex", "agent_status": "blocked"]),
                .object(["pane_id": "c", "workspace_id": "w1", "tab_id": "t1", "agent": "claude", "agent_status": "blocked"]),
            ]),
        ]))
        let urgent = ["c", "b", "a"].compactMap { snap.pane($0) }
        let rows = AgentAttention.needsYou(snap, urgent: urgent)
        XCTAssertEqual(rows.map(\.tab.id), ["t1", "t2"])
        XCTAssertEqual(rows.map(\.pane.id), ["c", "b"])
        let split = AgentAttention.split(snap, workspaces: snap.workspaces, sort: .herdr, urgent: urgent, pin: nil)
        XCTAssertEqual(split.working.map(\.id) + split.settled.map(\.id), [])
    }

    /// A tab where Claude Code opened Antigravity in a split lists both:
    /// the second agent is a row of its own (Discord: hanslin1666).
    func testEveryAgentInATabIsListed() {
        let snap = HerdrSnapshot(.object([
            "workspaces": .array([.object(["workspace_id": "w1", "label": "alma"])]),
            "tabs": .array([.object(["tab_id": "t1", "workspace_id": "w1"]), .object(["tab_id": "t2", "workspace_id": "w1"])]),
            "panes": .array([
                .object(["pane_id": "sh", "workspace_id": "w1", "tab_id": "t1", "agent_status": "idle"]),
                .object(["pane_id": "cc", "workspace_id": "w1", "tab_id": "t1", "agent": "claude", "agent_status": "working"]),
                .object(["pane_id": "ag", "workspace_id": "w1", "tab_id": "t1", "agent": "antigravity", "agent_status": "idle"]),
                .object(["pane_id": "x", "workspace_id": "w1", "tab_id": "t2", "agent": "codex", "agent_status": "idle"]),
            ]),
        ]))
        XCTAssertEqual(AgentAttention.furtherAgents(snap.tab("t1")!, snap).map(\.id), ["ag"])
        XCTAssertEqual(AgentAttention.furtherAgents(snap.tab("t2")!, snap).map(\.id), [])
    }

    /// A main chat's sub-agents go with its tab, never into the list on
    /// their own: one working puts the tab in Working, one asking puts it
    /// once in Needs You and out of both (X: Miaouqb5l saw each twice).
    func testSubAgentsGoWithTheirTab() {
        func snap(_ kid: String) -> HerdrSnapshot {
            HerdrSnapshot(.object([
                "workspaces": .array([.object(["workspace_id": "w1", "label": "alma"])]),
                "tabs": .array([.object(["tab_id": "t1", "workspace_id": "w1"]), .object(["tab_id": "t2", "workspace_id": "w1"])]),
                "panes": .array([
                    .object(["pane_id": "lead", "workspace_id": "w1", "tab_id": "t1", "agent": "claude", "agent_status": "idle"]),
                    .object(["pane_id": "a", "workspace_id": "w1", "tab_id": "t1", "agent": "claude", "agent_status": .string(kid)]),
                    .object(["pane_id": "b", "workspace_id": "w1", "tab_id": "t1", "agent": "claude", "agent_status": "idle"]),
                    .object(["pane_id": "c", "workspace_id": "w1", "tab_id": "t1", "agent": "claude", "agent_status": "idle"]),
                    .object(["pane_id": "x", "workspace_id": "w1", "tab_id": "t2", "agent": "codex", "agent_status": "idle"]),
                ]),
            ]))
        }
        let working = snap("working")
        XCTAssertEqual(AgentAttention.furtherAgents(working.tab("t1")!, working).map(\.id), ["a", "b", "c"])
        var split = AgentAttention.split(working, workspaces: working.workspaces, sort: .herdr, urgent: [], pin: nil)
        XCTAssertEqual(split.working.map(\.id), ["t1"])
        XCTAssertEqual(split.settled.map(\.id), ["t2"])

        let asking = snap("blocked")
        let urgent = asking.panes.filter { $0.agentStatus == .blocked }
        XCTAssertEqual(AgentAttention.needsYou(asking, urgent: urgent).map(\.tab.id), ["t1"])
        split = AgentAttention.split(asking, workspaces: asking.workspaces, sort: .herdr, urgent: urgent, pin: nil)
        XCTAssertEqual(split.working.map(\.id) + split.settled.map(\.id), ["t2"])
    }
}
