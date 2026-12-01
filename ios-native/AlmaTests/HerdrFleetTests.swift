import XCTest
@testable import Alma

/// One agents list over every paired computer (X: @Orz_C): each computer's
/// herdr numbers its own tabs and panes, so the same id on two computers
/// must stay two agents, and every action must reach the right computer.
@MainActor
final class HerdrFleetTests: XCTestCase {
    private static func raw(_ chats: [(tab: String, status: String, kind: String?)], space: String) -> JSONValue {
        var tabs: [JSONValue] = [], panes: [JSONValue] = []
        for c in chats {
            tabs.append(.object(["tab_id": .string(c.tab), "workspace_id": "w1", "label": .string(c.tab), "agent_status": .string(c.status)]))
            var pane: [String: JSONValue] = ["pane_id": .string("p" + c.tab.dropFirst()), "workspace_id": "w1", "tab_id": .string(c.tab),
                                             "agent": "claude", "agent_status": .string(c.status)]
            if let k = c.kind { pane["blocked_kind"] = .string(k) }
            panes.append(.object(pane))
        }
        return .object([
            "workspaces": .array([.object(["workspace_id": "w1", "label": .string(space)])]),
            "tabs": .array(tabs), "panes": .array(panes),
        ])
    }

    private static func model(_ raw: JSONValue) -> AgentsModel {
        let m = AgentsModel(backend: FakeHerdrBackend(reachable: false))
        m.devShow(raw)
        return m
    }

    /// The Mac on screen and a second one, both with t1/p1/w1.
    private static func fleet() -> (AgentFleet, here: AgentsModel, studio: AgentsModel) {
        let here = model(raw([("t1", "blocked", "approve"), ("t2", "working", nil)], space: "alma"))
        let studio = model(raw([("t1", "blocked", "ask"), ("t3", "done", nil)], space: "ml-lab"))
        let fleet = AgentFleet([
            .init(id: "mac", title: "Mac mini", model: here, scope: nil),
            .init(id: "studio-id", title: "Studio", model: studio, scope: "studio-id"),
        ])
        return (fleet, here, studio)
    }

    func testScopedIdsRoundTrip() {
        XCTAssertEqual(HerdrScope.scoped("p1", nil), "p1", "the computer on screen keeps herdr's own ids")
        let id = HerdrScope.scoped("p1", "studio-id")
        XCTAssertNotEqual(id, "p1")
        XCTAssertEqual(HerdrScope.split(id).scope, "studio-id")
        XCTAssertEqual(HerdrScope.local(id), "p1")
        XCTAssertNil(HerdrScope.split("p1").scope)
        XCTAssertEqual(HerdrScope.local("p1"), "p1")
    }

    func testCollidingIdsStayDistinct() {
        let (fleet, _, _) = Self.fleet()
        let snap = fleet.snapshot
        XCTAssertEqual(snap.workspaces.count, 2)
        XCTAssertEqual(Set(snap.workspaces.map(\.id)).count, 2, "w1 twice is two workspaces")
        XCTAssertEqual(Set(snap.tabs.map(\.id)).count, 4)
        XCTAssertEqual(Set(snap.panes.map(\.id)).count, 4)
        let studioP1 = HerdrScope.scoped("p1", "studio-id")
        XCTAssertEqual(snap.pane("p1")?.blockedKind, "approve")
        XCTAssertEqual(snap.pane(studioP1)?.blockedKind, "ask")
        // A scoped pane points at its own computer's tab and workspace.
        XCTAssertEqual(snap.pane(studioP1)?.tabID, HerdrScope.scoped("t1", "studio-id"))
        XCTAssertEqual(snap.pane(studioP1)?.workspaceID, HerdrScope.scoped("w1", "studio-id"))
        XCTAssertEqual(snap.workspace(HerdrScope.scoped("w1", "studio-id"))?.label, "ml-lab")
    }

    func testEachIdFindsItsOwnComputer() {
        let (fleet, here, studio) = Self.fleet()
        XCTAssertTrue(fleet.member(for: "p1")?.model === here)
        XCTAssertTrue(fleet.member(for: HerdrScope.scoped("p1", "studio-id"))?.model === studio)
        XCTAssertEqual(fleet.computer(of: HerdrScope.scoped("t1", "studio-id")), "Studio")
        XCTAssertEqual(fleet.computer(of: "t1"), "Mac mini")
        // One computer listed: no name on the rows.
        let one = AgentFleet([.init(id: "mac", title: "Mac mini", model: here, scope: nil)])
        XCTAssertNil(one.computer(of: "t1"))
        XCTAssertTrue(one.snapshot == here.snapshot)
    }

    func testNeedsYouMergesEveryComputer() {
        let (fleet, _, _) = Self.fleet()
        let ids = fleet.needsYou.map(\.id)
        XCTAssertEqual(Set(ids), ["p1", HerdrScope.scoped("p1", "studio-id")])
    }

    func testHandledIsPerComputer() {
        let (fleet, here, studio) = Self.fleet()
        let studioP1 = HerdrScope.scoped("p1", "studio-id")
        guard let pane = fleet.snapshot.pane(studioP1) else { return XCTFail("no studio p1") }
        let key = fleet.markHandled(pane)
        XCTAssertNotNil(key)
        XCTAssertEqual(key.map { HerdrScope.split($0).scope }, "studio-id")
        XCTAssertTrue(here.handled.isEmpty, "Studio's p1 handled leaves this Mac's p1 waiting")
        XCTAssertFalse(studio.handled.isEmpty)
        XCTAssertEqual(fleet.needsYou.map(\.id), ["p1"])
        fleet.unmarkHandled(key!)
        XCTAssertTrue(studio.handled.isEmpty)
        XCTAssertEqual(fleet.needsYou.count, 2)
    }

    func testOfflineComputerKeepsItsLastState() {
        let (fleet, _, _) = Self.fleet()
        // Neither model ever connected: each is offline, its snapshot kept.
        XCTAssertTrue(fleet.isOffline(HerdrScope.scoped("t3", "studio-id")))
        XCTAssertEqual(fleet.snapshot.tab(HerdrScope.scoped("t3", "studio-id"))?.agentStatus, .done)
    }
}
