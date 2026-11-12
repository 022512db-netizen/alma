import XCTest
@testable import Alma

/// The composers' sent-message history (ComposerHistory.swift).
@MainActor final class ComposerHistoryTests: XCTestCase {
    private func fresh() -> (ComposerHistory, UserDefaults) {
        let name = "test.history.\(UUID().uuidString)"
        let d = UserDefaults(suiteName: name)!
        return (ComposerHistory(key: "h", defaults: d), d)
    }

    func testWalksOlderThenBackToEmpty() {
        let (h, _) = fresh()
        XCTAssertNil(h.step(box: "b", older: true, text: ""), "no history: the swipe is not taken")
        h.add("one", box: "b")
        h.add("two", box: "b")
        h.add("two", box: "b")
        h.add("  ", box: "b")
        XCTAssertEqual(h.items, ["one", "two"])
        XCTAssertEqual(h.step(box: "b", older: true, text: ""), "two")
        XCTAssertEqual(h.step(box: "b", older: true, text: "two"), "one")
        XCTAssertNil(h.step(box: "b", older: true, text: "one"), "the oldest stays")
        XCTAssertEqual(h.step(box: "b", older: false, text: "one"), "two")
        XCTAssertEqual(h.step(box: "b", older: false, text: "two"), "")
        XCTAssertNil(h.step(box: "b", older: false, text: ""))
    }

    func testLeavesWritingAlone() {
        let (h, _) = fresh()
        h.add("one", box: "b")
        XCTAssertNil(h.step(box: "b", older: true, text: "draft"))
        XCTAssertEqual(h.step(box: "b", older: true, text: ""), "one")
        XCTAssertNil(h.step(box: "b", older: false, text: "one!"), "an edited recall is the user's")
    }

    func testPersistsAndCaps() {
        let (h, d) = fresh()
        for i in 0..<(ComposerHistory.limit + 5) { h.add("m\(i)", box: "b") }
        XCTAssertEqual(h.items.count, ComposerHistory.limit)
        XCTAssertEqual(h.items.first, "m5")
        XCTAssertEqual(ComposerHistory(key: "h", defaults: d).items, h.items)
    }

    func testOnlyAFlickIsASwipe() {
        XCTAssertEqual(HistorySwipe.direction(translation: CGSize(width: 4, height: -40), duration: 0.15), true)
        XCTAssertEqual(HistorySwipe.direction(translation: CGSize(width: 0, height: 40), duration: 0.15), false)
        XCTAssertNil(HistorySwipe.direction(translation: CGSize(width: 0, height: -40), duration: 0.8), "slow: a drag-select or the loupe")
        XCTAssertNil(HistorySwipe.direction(translation: CGSize(width: 50, height: -40), duration: 0.15), "sideways")
        XCTAssertNil(HistorySwipe.direction(translation: CGSize(width: 0, height: -10), duration: 0.1), "too short")
    }
}
