import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// Rows of the next screen are built while the page is still and shown as
/// they are (RowsAhead), so that a long reply is not built in the frame it
/// scrolls in.
@MainActor
final class RowsAheadTests: XCTestCase {
    /// ThreadModel holds its AppModel unowned (ChatReturnPlaceTests).
    private static var apps: [AppModel] = []
    private var window: UIWindow?

    override func tearDown() {
        window?.isHidden = true
        window = nil
        super.tearDown()
    }

    private func message(_ i: Int, _ text: String? = nil) throws -> ChatMessage {
        let body = String(repeating: "A reply long enough to wrap over a few lines. ", count: 2 + i % 5)
        return try XCTUnwrap(ChatMessage([
            "id": .string("m\(i)"), "threadId": "rows-ahead", "createdAt": "2026-12-20T10:00:00.000Z",
            "message": ["role": .string(i % 2 == 0 ? "user" : "assistant"),
                        "parts": .array([["type": "text", "text": .string(text ?? "\(i) " + body)]])],
        ]))
    }

    private func seed(_ model: ThreadModel, count: Int = 200, generating: Bool = false, changed: [Int: String] = [:]) throws {
        let thread = try XCTUnwrap(ChatThread(["id": "rows-ahead", "title": "Rows", "createdAt": "2026-12-20T10:00:00.000Z",
                                               "updatedAt": "2026-12-20T10:00:00.000Z", "isGenerating": .bool(generating)]))
        model.devSeed(thread: thread, messages: try (0..<count).map { try message($0, changed[$0]) }, generating: generating)
    }

    private func open(generating: Bool = false) async throws -> (ThreadModel, ChatCollectionViewController, ChatListCollectionView) {
        let app = AppModel()
        Self.apps.append(app)
        let model = app.threadModel(for: "rows-ahead")
        try seed(model, generating: generating)
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIHostingController(rootView: NavigationStack { ChatView(model: model) }.environment(app))
        window.makeKeyAndVisible()
        self.window = window
        try await Task.sleep(for: .seconds(2.5))
        let cv = try XCTUnwrap(Self.list(in: window))
        var next: UIResponder? = cv
        while let r = next, !(r is ChatCollectionViewController) { next = r.next }
        return (model, try XCTUnwrap(next as? ChatCollectionViewController), cv)
    }

    private static func list(in view: UIView) -> ChatListCollectionView? {
        if let cv = view as? ChatListCollectionView { return cv }
        for sub in view.subviews { if let found = list(in: sub) { return found } }
        return nil
    }

    private func waiting(_ vc: ChatCollectionViewController) -> [BuiltRow] {
        vc.ahead.rows.values.filter { $0.content.superview === vc.ahead.room }
    }

    private func row(_ cell: UICollectionViewCell) -> BuiltRow? {
        (cell.contentConfiguration as? BuiltRowConfiguration)?.row
    }

    private func scroll(_ cv: UICollectionView, by dy: CGFloat) {
        cv.setContentOffset(CGPoint(x: 0, y: max(-cv.adjustedContentInset.top, cv.contentOffset.y + dy)), animated: false)
        cv.layoutIfNeeded()
    }

    /// The screen above a chat just opened waits built, and the cells that
    /// scroll in show those very rows, as high as they were laid out.
    func testTheNextScreenWaitsAndIsShownAsItIs() async throws {
        let (_, vc, cv) = try await open()
        let ready = waiting(vc)
        XCTAssertGreaterThan(ready.count, 1)
        XCTAssertGreaterThan(vc.ahead.rows.values.reduce(0) { $0 + $1.height }, cv.bounds.height * 1.5)
        let heights = Dictionary(uniqueKeysWithValues: ready.map { ($0.item, $0.height) })
        scroll(cv, by: -cv.bounds.height * 0.8)
        var shown = 0
        for cell in cv.visibleCells {
            guard let row = row(cell), let height = heights[row.item] else { continue }
            XCTAssertTrue(ready.contains { $0 === row }, "\(row.item) was built again")
            XCTAssertTrue(row.content.isDescendant(of: cell))
            XCTAssertEqual(cell.bounds.height, height, accuracy: 1)
            shown += 1
        }
        XCTAssertGreaterThan(shown, 1)
    }

    /// Turned round, the page has the rows below built, and those above go.
    func testRowsAreOnTheSideThePageGoesTo() async throws {
        let (_, vc, cv) = try await open()
        for _ in 0..<6 { scroll(cv, by: -cv.bounds.height * 0.8) }
        scroll(cv, by: 60)
        try await Task.sleep(for: .seconds(1.5))
        let bottom = try XCTUnwrap(cv.indexPathsForVisibleItems.map(\.item).max())
        let index = Dictionary(uniqueKeysWithValues: vc.appliedItems.enumerated().map { (AnyHashable($1), $0) })
        let ready = waiting(vc).compactMap { index[$0.item] }
        XCTAssertGreaterThan(ready.count, 1)
        XCTAssertGreaterThan(try XCTUnwrap(ready.min()), bottom)
    }

    /// A row goes with the cell it was in: a scroll through the whole chat
    /// holds on to a few screens of it at most.
    func testALongScrollLeavesNoRowsBehind() async throws {
        let (_, vc, cv) = try await open()
        var most = 0
        while cv.contentOffset.y > -cv.adjustedContentInset.top + 1 {
            scroll(cv, by: -cv.bounds.height * 0.5)
            most = max(most, vc.ahead.rows.count)
        }
        XCTAssertLessThan(most, 45, "of 200 rows")
        XCTAssertFalse(cv.visibleCells.isEmpty)
        for cell in cv.visibleCells {
            if let row = row(cell) { XCTAssertTrue(row.content.isDescendant(of: cell), "\(row.item) is blank") }
        }
    }

    func testAMemoryWarningLetsGoOfThemAll() async throws {
        let (_, vc, cv) = try await open()
        XCTAssertFalse(waiting(vc).isEmpty)
        NotificationCenter.default.post(name: UIApplication.didReceiveMemoryWarningNotification, object: UIApplication.shared)
        XCTAssertTrue(vc.ahead.rows.isEmpty)
        XCTAssertTrue(vc.ahead.room.subviews.isEmpty)
        for cell in cv.visibleCells {
            if let row = row(cell) { XCTAssertTrue(row.content.isDescendant(of: cell), "\(row.item) is blank") }
        }
    }

    /// The page follows a reply being written: no work beside it. Once it
    /// is done the rows are built.
    func testNothingIsBuiltWhileAReplyIsFollowed() async throws {
        let (model, vc, _) = try await open(generating: true)
        XCTAssertTrue(vc.ahead.room.subviews.isEmpty)
        try seed(model, generating: false)
        try await Task.sleep(for: .seconds(2))
        XCTAssertFalse(vc.ahead.room.subviews.isEmpty)
    }

    /// A row that changed while it waited is not shown as it was.
    func testARowChangedWhileItWaitsIsBuiltAgain() async throws {
        let (model, vc, cv) = try await open()
        let top = try XCTUnwrap(cv.indexPathsForVisibleItems.map(\.item).min())
        guard case .message(let key) = vc.appliedItems[top - 1] else { return XCTFail("a message above") }
        let old = try XCTUnwrap(vc.ahead.rows[ChatListItem.message(key)])
        let i = try XCTUnwrap(Int(key.drop { !$0.isNumber }))
        try seed(model, changed: [i: "Changed"])
        let height = old.height
        try await Task.sleep(for: .milliseconds(100))
        scroll(cv, by: -cv.bounds.height * 0.3)
        try await Task.sleep(for: .milliseconds(100))
        let cell = try XCTUnwrap(cv.cellForItem(at: IndexPath(item: top - 1, section: 0)))
        let now = try XCTUnwrap(row(cell))
        XCTAssertEqual((now.box as? CellPayloadBox)?.payload.message.plainText, "Changed")
        XCTAssertTrue(now.content.isDescendant(of: cell))
        XCTAssertLessThan(cell.bounds.height, height - 20)
    }

    @Observable final class Tall {
        var height: CGFloat = 120
    }

    private struct TallRow: View {
        let tall: Tall
        var body: some View { Color.red.frame(height: tall.height).modifier(CellTopAnchored()) }
    }

    /// A picture or a widget loads while its row waits, or a fold closes
    /// once it is shown: its cell is as high as it is by then.
    func testACellIsAsHighAsItsRowHasBecome() async throws {
        let (_, vc, cv) = try await open()
        // The farthest: the list may have a cell for the nearest already.
        let i = try XCTUnwrap(vc.appliedItems.firstIndex { vc.ahead.rows[$0]?.content.superview === vc.ahead.room })
        let old = try XCTUnwrap(vc.ahead.rows[vc.appliedItems[i]])
        let tall = Tall()
        let content = UIHostingConfiguration { TallRow(tall: tall) }.margins(.all, 0).makeContentView()
        vc.ahead.add(BuiltRow(item: old.item, box: old.box, content: content), width: old.content.bounds.width)
        XCTAssertEqual(content.bounds.height, 120, accuracy: 1)
        tall.height = 260
        try await Task.sleep(for: .milliseconds(200))
        while cv.cellForItem(at: IndexPath(item: i, section: 0)) == nil, cv.contentOffset.y > 0 { scroll(cv, by: -40) }
        let cell = try XCTUnwrap(cv.cellForItem(at: IndexPath(item: i, section: 0)))
        XCTAssertTrue(content.isDescendant(of: cell))
        XCTAssertEqual(cell.bounds.height, 260, accuracy: 1)
        // Not in the very frame it scrolled in: UIKit misses that one, in
        // cells of any kind.
        try await Task.sleep(for: .milliseconds(100))
        for height in [90, 310] as [CGFloat] {
            tall.height = height
            try await Task.sleep(for: .milliseconds(200))
            XCTAssertEqual(cell.bounds.height, height, accuracy: 1)
            XCTAssertEqual(content.bounds.height, height, accuracy: 1)
        }
    }

    /// Two cells for one row: the one asked last has it, the other is given
    /// it back when it is shown again.
    func testACellTakesItsRowBack() {
        let content = UIHostingConfiguration { Text("row") }.makeContentView()
        let row = BuiltRow(item: ChatListItem.message("a"), box: NSObject(), content: content)
        let a = UICollectionViewCell(frame: CGRect(x: 0, y: 0, width: 300, height: 50))
        let b = UICollectionViewCell(frame: a.frame)
        a.contentConfiguration = BuiltRowConfiguration(row: row)
        b.contentConfiguration = BuiltRowConfiguration(row: row)
        XCTAssertTrue(content.isDescendant(of: b))
        a.contentConfiguration = a.contentConfiguration
        XCTAssertTrue(content.isDescendant(of: a))
        XCTAssertFalse(content.isDescendant(of: b))
    }
}
