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
}
