import XCTest
@testable import Alma

/// A star pins a thread to the top of its own project; "No project" stays newest first.
final class ThreadGroupingTests: XCTestCase {
    private func thread(_ id: String, day: Int, ws: String?, fav: Bool = false) -> ChatThread {
        var json: [String: JSONValue] = [
            "id": .string(id),
            "updatedAt": .string(String(format: "2026-01-%02dT00:00:00Z", day)),
            "isFavorited": .bool(fav),
        ]
        if let ws { json["workspaceId"] = .string(ws) }
        return ChatThread(.object(json))!
    }

    func testFavoritesLeadTheirProjectOnly() {
        let ws = Workspace(.object(["id": "p", "name": "Proj"]))!
        let threads = [
            thread("a", day: 5, ws: "p"),
            thread("b", day: 1, ws: "p", fav: true),
            thread("c", day: 4, ws: "p"),
            thread("d", day: 3, ws: "p", fav: true),
            thread("x", day: 2, ws: nil, fav: true),
            thread("y", day: 6, ws: nil),
        ]
        let groups = ThreadGrouping.groups(threads: threads, workspaces: [ws])
        XCTAssertEqual(groups.map(\.id), ["p", ThreadGrouping.uncategorized])
        XCTAssertEqual(groups[0].threads.map(\.id), ["d", "b", "a", "c"])
        XCTAssertEqual(groups[1].threads.map(\.id), ["y", "x"])
    }

    func testPendingFavoriteStateDecides() {
        let threads = [thread("a", day: 2, ws: "p"), thread("b", day: 1, ws: "p")]
        XCTAssertEqual(ThreadGrouping.projectOrdered(threads, isFavorited: { $0.id == "b" }).map(\.id), ["b", "a"])
    }

    func testGroupsFoldToTheFirstFive() {
        let threads = (1...8).map { thread("t\($0)", day: 10 - $0, ws: "p") }
        let folded = ThreadGrouping.folded(threads, revealed: false, openId: nil)
        XCTAssertEqual(folded.shown.map(\.id), ["t1", "t2", "t3", "t4", "t5"])
        XCTAssertEqual(folded.hidden, 3)

        let open = ThreadGrouping.folded(threads, revealed: false, openId: "t7")
        XCTAssertEqual(open.shown.map(\.id), ["t1", "t2", "t3", "t4", "t5", "t7"])
        XCTAssertEqual(open.hidden, 2)

        let all = ThreadGrouping.folded(threads, revealed: true, openId: nil)
        XCTAssertEqual(all.shown.count, 8)
        XCTAssertEqual(all.hidden, 3)

        let short = ThreadGrouping.folded(Array(threads.prefix(5)), revealed: false, openId: nil)
        XCTAssertEqual(short.shown.count, 5)
        XCTAssertNil(short.hidden)
    }
}
