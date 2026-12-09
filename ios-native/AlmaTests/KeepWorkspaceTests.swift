import XCTest
@testable import Alma

/// Closing a workspace's last tab leaves a terminal in its folder, so the
/// workspace stays (Discord: INNOKSADK).
@MainActor
final class KeepWorkspaceTests: XCTestCase {
    private func tab(_ id: String, _ ws: String) -> HerdrTab {
        HerdrTab(JSONValue.parse(#"{"tab_id":"\#(id)","workspace_id":"\#(ws)"}"#)!)!
    }

    private func pane(_ id: String, _ tab: String, _ ws: String, _ cwd: String) -> HerdrPane {
        HerdrPane(JSONValue.parse(#"{"pane_id":"\#(id)","tab_id":"\#(tab)","workspace_id":"\#(ws)","cwd":"\#(cwd)"}"#)!)!
    }

    func testLastTabKeepsItsWorkspace() {
        var snap = HerdrSnapshot.empty
        snap.tabs = [tab("t1", "w1"), tab("t2", "w2"), tab("t3", "w2")]
        snap.panes = [pane("p1", "t1", "w1", "/src/app"), pane("p2", "t2", "w2", "/src/b"), pane("p3", "t3", "w2", "/src/b")]
        let keep = AgentsModel.keepWorkspaceParams(snap, snap.tabs[0])
        XCTAssertEqual(keep?["workspace_id"]?.string, "w1")
        XCTAssertEqual(keep?["cwd"]?.string, "/src/app")
        XCTAssertNil(AgentsModel.keepWorkspaceParams(snap, snap.tabs[1]))
    }
}
