import XCTest

/// A swipe to the left that starts on the turn rail is not the rail's: it
/// must not jump the conversation to the message under the finger when it
/// lifts (Discord: Been: the page flashed from place to place). A tap at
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

        start.tap()
        let moved = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value != %@", before), object: rail)
        XCTAssertEqual(XCTWaiter().wait(for: [moved], timeout: 5), .completed, "a tap at the same spot did not jump, so the swipe proved nothing")
    }
}
