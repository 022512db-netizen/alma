import XCTest

/// A swipe to the left that starts on the turn rail is not the rail's: it
/// must not jump the conversation to the message under the finger when it
/// lifts (Discord: Been: the page flashed from place to place). A hold at
/// the same spot still jumps, so the spot is one that would.
final class TurnRailSwipeUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    func testSidewaysSwipeOnTheRailDoesNotJump() {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_DESIGN_IDLE": "1", "ALMA_DEV_DESIGN_LONG": "12"]
        app.launch()
        let rail = app.descendants(matching: .any).matching(identifier: "turnRail").firstMatch
        XCTAssertTrue(rail.waitForExistence(timeout: 30), "no rail")
        sleep(2)
        let before = rail.value as? String ?? ""
        XCTAssertFalse(before.isEmpty, "the rail reads no place")
        // Near the rail's top: the first messages, far from the end read now.
        let start = rail.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.12))
        let end = start.withOffset(CGVector(dx: -180, dy: 4))
        start.press(forDuration: 0.05, thenDragTo: end, withVelocity: .default, thenHoldForDuration: 0)
        sleep(2)
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        XCTAssertEqual(rail.value as? String, before, "a sideways swipe from the rail jumped the conversation")

        start.press(forDuration: 0.5)
        let moved = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value != %@", before), object: rail)
        XCTAssertEqual(XCTWaiter().wait(for: [moved], timeout: 5), .completed, "a hold at the same spot did not jump, so the swipe proved nothing")
    }

    /// A thumb scrolling the conversation by the right edge is not taking
    /// the rail (Discord: Been): a swipe along it that moves at once
    /// scrolls, and a tap on it jumps nowhere. Only a hold takes the rail.
    func testQuickSwipeOnTheRailScrolls() {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_DESIGN_IDLE": "1", "ALMA_DEV_DESIGN_LONG": "12"]
        app.launch()
        let rail = app.descendants(matching: .any).matching(identifier: "turnRail").firstMatch
        XCTAssertTrue(rail.waitForExistence(timeout: 30), "no rail")
        sleep(2)
        let before = rail.value as? String ?? ""
        let ends = before.components(separatedBy: " / ")
        XCTAssertTrue(ends.count == 2 && ends[0] == ends[1], "not at the end to begin with: \(before)")
        let count = Int(ends[1]) ?? 0
        // On one of the first ticks: a jump would land far from the end.
        let start = rail.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.1))
        start.tap()
        sleep(2)
        XCTAssertEqual(rail.value as? String, before, "a tap on the rail jumped the conversation")

        start.press(forDuration: 0.02, thenDragTo: start.withOffset(CGVector(dx: 0, dy: 320)), withVelocity: 800, thenHoldForDuration: 0.1)
        sleep(2)
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        let after = rail.value as? String ?? ""
        XCTAssertNotEqual(after, before, "a swipe on the rail did not scroll the conversation")
        let at = Int(after.components(separatedBy: " / ").first ?? "") ?? 0
        XCTAssertGreaterThan(at, count / 2, "a swipe on the rail jumped to the message under the finger: \(after)")
    }
    /// A drag down the rail that ends on (or past) its last tick reaches the
    /// last message sent (Discord: Been: dragged down, the last nodes would
    /// not take, the conversation stayed a few messages short).
    func testDragDownReachesTheLastMessage() {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_DESIGN_IDLE": "1", "ALMA_DEV_DESIGN_LONG": "12"]
        app.launch()
        let rail = app.descendants(matching: .any).matching(identifier: "turnRail").firstMatch
        XCTAssertTrue(rail.waitForExistence(timeout: 30), "no rail")
        sleep(2)
        let last = rail.value as? String ?? ""
        let ends = last.components(separatedBy: " / ")
        XCTAssertTrue(ends.count == 2 && ends[0] == ends[1], "not at the end to begin with: \(last)")
        let h = rail.frame.height
        let top = rail.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0))
        // From the rail's last tick (44pt above its foot) to past its foot.
        for (i, end) in [h - 44, h - 36, h - 20, h - 4, h + 30].enumerated() {
            top.withOffset(CGVector(dx: 0, dy: 50)).press(forDuration: 0.5)
            let away = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value != %@", last), object: rail)
            XCTAssertEqual(XCTWaiter().wait(for: [away], timeout: 5), .completed, "a hold near the top did not jump (\(i))")
            sleep(1)
            let from = top.withOffset(CGVector(dx: 0, dy: 50))
            from.press(forDuration: 0.5, thenDragTo: top.withOffset(CGVector(dx: 0, dy: end)), withVelocity: 250, thenHoldForDuration: 0.3)
            let back = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value == %@", last), object: rail)
            let ok = XCTWaiter().wait(for: [back], timeout: 4) == .completed
            if !ok { add(XCTAttachment(screenshot: XCUIScreen.main.screenshot())) }
            XCTAssertTrue(ok, "a drag down to \(Int(end)) of \(Int(h)) left the rail at \(rail.value as? String ?? "?"), not \(last)")
        }
    }

    /// A hold on the rail where a turn's "Collapse all" button lies under
    /// it takes the rail (Discord:
    /// Been: the last ticks, over the latest turn's "N tools used" bar,
    /// would hardly take a finger).
    /// A "Collapse all" under the rail's strip (the end of the latest turn's
    /// tool bar) kept the hold from ever beginning there, and the lift
    /// tapped it instead (Discord: Been).
    func testHoldOverAFoldButtonTakesTheRail() {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_DESIGN_IDLE": "1", "ALMA_DEV_DESIGN_LONG": "12"]
        app.launch()
        let rail = app.descendants(matching: .any).matching(identifier: "turnRail").firstMatch
        XCTAssertTrue(rail.waitForExistence(timeout: 30), "no rail")
        sleep(2)
        let strip = rail.frame
        var target: XCUIElement?
        for _ in 0..<8 {
            target = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Collapse all' OR label CONTAINS 'Expand all' OR label CONTAINS '收起全部' OR label CONTAINS '展开全部'")).allElementsBoundByIndex.first { b in
                let f = b.frame
                return b.isHittable && f.maxX > strip.minX + 4 && f.midY > strip.minY + 8 && f.midY < strip.maxY - 8
            }
            if target != nil { break }
            app.swipeDown(velocity: .slow)
            sleep(1)
        }
        guard let button = target else { return XCTFail("no fold button under the rail's strip") }
        sleep(1)
        let label = button.label
        let at = app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: max(strip.minX + 6, button.frame.maxX - 6), dy: button.frame.midY))
        // Held, then off to the left: the rail lets go without a jump, and
        // the lift (still over the button) must not tap it.
        at.press(forDuration: 0.6, thenDragTo: at.withOffset(CGVector(dx: -40, dy: 0)), withVelocity: 200, thenHoldForDuration: 0.2)
        sleep(1)
        XCTAssertEqual(button.label, label, "the lift tapped the fold button under the rail")
        // Held, then up along the rail: it scrubs back to an earlier turn.
        let before = rail.value as? String
        at.press(forDuration: 0.6, thenDragTo: at.withOffset(CGVector(dx: 0, dy: -120)), withVelocity: 200, thenHoldForDuration: 0.3)
        sleep(2)
        XCTAssertNotEqual(rail.value as? String, before, "a hold over the fold button did not take the rail")
    }
}
