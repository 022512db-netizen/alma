import XCTest
@testable import Alma

/// The archived chats are each workspace's: grouped under their workspace,
/// or only one workspace's.
final class ArchiveGroupsTests: XCTestCase {
    private func chat(_ id: String, _ wsID: String, _ ws: String) -> HerdrArchivedChat {
        HerdrArchivedChat(JSONValue.parse(#"{"id":"\#(id)","archived_at":1,"workspace_id":"\#(wsID)","workspace":"\#(ws)","agent":"claude"}"#)!)!
    }

    private func ws(_ id: String, _ label: String) -> HerdrWorkspace {
        HerdrWorkspace(JSONValue.parse(#"{"workspace_id":"\#(id)","label":"\#(label)"}"#)!)!
    }

    func testGroupsByWorkspace() {
        let chats = [chat("new", "w2", "site"), chat("mid", "w1", "alma"), chat("old", "w2", "site")]
        var snap = HerdrSnapshot()
        snap.workspaces = [ws("w1", "alma"), ws("w2", "site")]
        let all = ArchivedChatsView.groups(chats, in: nil, snapshot: snap)
        XCTAssertEqual(all.map(\.label), ["alma", "site"])
        XCTAssertEqual(all.map { $0.chats.map(\.id) }, [["mid"], ["new", "old"]])
        let one = ArchivedChatsView.groups(chats, in: snap.workspaces[1], snapshot: snap)
        XCTAssertEqual(one.map { $0.chats.map(\.id) }, [["new", "old"]])
    }

    func testWorkspaceHerdrNoLongerHas() {
        let chats = [chat("a", "w9", "site"), chat("b", "w1", "alma")]
        var snap = HerdrSnapshot()
        snap.workspaces = [ws("w1", "alma"), ws("w5", "site")]
        // By label when herdr no longer has its id.
        XCTAssertEqual(ArchivedChatsView.groups(chats, in: snap.workspaces[1], snapshot: snap).first?.chats.map(\.id), ["a"])
        XCTAssertEqual(ArchivedChatsView.groups(chats, in: nil, snapshot: snap).map(\.label), ["alma", "site"])
        // Workspaces the Mac no longer has follow its own, by name, not by age.
        var gone = HerdrSnapshot()
        gone.workspaces = [ws("w7", "web")]
        let late = [chat("n", "w8", "zeta"), chat("o", "w9", "beta"), chat("p", "w7", "web")]
        XCTAssertEqual(ArchivedChatsView.groups(late, in: nil, snapshot: gone).map(\.label), ["web", "beta", "zeta"])
    }

    /// An older Mac still sends its auto-archive settings: only the chats are read,
    /// and nothing on the page can turn archiving on again (postmortem/356).
    func testOldMacsAutoArchiveSettingsAreIgnored() {
        let j = JSONValue.parse(#"{"settings":{"enabled":true,"max_tabs":6,"idle_hours":3,"sleep_enabled":true},"chats":[{"id":"a","archived_at":2000,"agent":"claude","title":"Release"},{"id":"b","archived_at":1000,"agent":"codex"}]}"#)
        let archive = HerdrArchive(j)
        XCTAssertEqual(archive?.chats.map(\.id), ["a", "b"])
        XCTAssertEqual(archive?.chats.first?.displayTitle, "Release")
        XCTAssertNil(HerdrArchive(JSONValue.parse(#"{"settings":{"enabled":false}}"#)))
    }
}
