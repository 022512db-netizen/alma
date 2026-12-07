import XCTest

/// A hold on a herdr chat's message rail jumps the conversation, wherever
/// the bar stands: on an iPhone Duo it stands along the window's right edge,
/// and there a hold on the rail did nothing at all (reported by the user).
final class HerdrRailHoldUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    func testHoldOnTheRailJumps() {
        let app = launch(open: true)
        holdAlongTheRail(app)
    }

    /// The chat opened from the list, as a finger opens it: on an iPhone
    /// Duo the page slides into the app's split view, which UIKit moves
    /// without SwiftUI laying the rail out again.
    func testHoldOnTheRailAfterOpeningFromTheList() throws {
        let app = launch(open: false, split: true)
        // The Duo's inner screen: wider than any phone's portrait window.
        try XCTSkipUnless(app.windows.firstMatch.frame.width > 440, "an iPhone Duo's split view")
        // The split view opens on Alma's own chats: herdr's list is a tap away.
        let agents = app.buttons["Agents"].firstMatch
        if agents.waitForExistence(timeout: 10) { agents.tap() }
        let row = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Settings redesign'")).firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 30), "no row for p3")
        sleep(2)
        // Off the bottom of a short window: fold the groups above it.
        for group in ["Needs You", "Working"] {
            let header = app.buttons[group].firstMatch
            if header.exists && header.isHittable { header.tap(); sleep(1) }
        }
        row.tap()
        holdAlongTheRail(app)
    }

    /// On an iPhone Duo the bar stands beside the rail, and its touch area
    /// reaches over the ticks: a finger on them, next to the bar's buttons
    /// (Back above all), landed in the bar and the hold did nothing
    /// (reported by the user, twice). Each hold here is on the ticks' own
    /// column, at a bar button's height.
    func testHoldOnTheTicksBesideTheBar() throws {
        let app = launch(open: false, split: true)
        try XCTSkipUnless(app.windows.firstMatch.frame.width > 440, "an iPhone Duo's split view")
        let agents = app.buttons["Agents"].firstMatch
        if agents.waitForExistence(timeout: 10) { agents.tap() }
        let row = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Settings redesign'")).firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 30), "no row for p3")
        sleep(2)
        for group in ["Needs You", "Working"] {
            let header = app.buttons[group].firstMatch
            if header.exists && header.isHittable { header.tap(); sleep(1) }
        }
        row.tap()
        let rail = app.descendants(matching: .any).matching(identifier: "turnRail").firstMatch
        XCTAssertTrue(rail.waitForExistence(timeout: 30), "no rail")
        sleep(3)
        let window = app.windows.firstMatch.frame
        let bar = app.buttons.allElementsBoundByIndex
            .filter { $0.frame.minX > rail.frame.maxX && $0.frame.midY > rail.frame.minY && $0.frame.midY < rail.frame.maxY }
            .map { ($0.label, $0.frame.midY) }
        print("rail \(rail.frame) window \(window) bar \(bar)")
        XCTAssertFalse(bar.isEmpty, "no bar beside the rail")
        XCTAssertTrue(bar.contains { $0.0 == "Back" }, "no Back beside the rail")
        let origin = app.coordinate(withNormalizedOffset: .zero)
        var last = rail.value as? String ?? ""
        for (label, y) in bar {
            origin.withOffset(CGVector(dx: rail.frame.maxX - 3, dy: y)).press(forDuration: 0.6)
            let moved = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value != %@", last), object: rail)
            let took = XCTWaiter().wait(for: [moved], timeout: 4) == .completed
            let now = rail.value as? String ?? ""
            print("hold beside \(label) at \(Int(y)): \(last) → \(now)")
            XCTAssertTrue(took, "a hold on the ticks beside \(label) did nothing (\(last))")
            last = now
            sleep(1)
        }
    }

    /// A human thumb aiming at the ticks beside an iPhone Duo's vertical bar
    /// often lands in the empty margin just to the right of `rail.frame.maxX`
    /// (left of the bar capsules). Holding and scrubbing there takes the rail
    /// without firing Back or opening More, while tapping a bar button still works.
    func testHoldInTrailingGutterBesideTheBarAndDrag() throws {
        let app = launch(open: false, split: true)
        try XCTSkipUnless(app.windows.firstMatch.frame.width > 440, "an iPhone Duo's split view")
        let agents = app.buttons["Agents"].firstMatch
        if agents.waitForExistence(timeout: 10) { agents.tap() }
        let row = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Settings redesign'")).firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 30), "no row for p3")
        sleep(2)
        for group in ["Needs You", "Working"] {
            let header = app.buttons[group].firstMatch
            if header.exists && header.isHittable { header.tap(); sleep(1) }
        }
        row.tap()
        let rail = app.descendants(matching: .any).matching(identifier: "turnRail").firstMatch
        XCTAssertTrue(rail.waitForExistence(timeout: 30), "no rail")
        sleep(2)
        let back = app.buttons["Back"].firstMatch
        let more = app.buttons["More"].firstMatch
        XCTAssertTrue(back.exists && more.exists, "expected Back and More beside the rail")
        let origin = app.coordinate(withNormalizedOffset: .zero)
        let before = rail.value as? String ?? ""
        // Hold +6pt past rail.frame.maxX beside Back (still left of capsule).
        origin.withOffset(CGVector(dx: rail.frame.maxX + 6, dy: back.frame.midY)).press(forDuration: 0.5)
        let movedTop = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value != %@", before), object: rail)
        XCTAssertEqual(XCTWaiter().wait(for: [movedTop], timeout: 4), .completed, "hold in trailing gutter beside Back did nothing (\(before))")
        XCTAssertTrue(rail.exists, "hold in trailing gutter popped Back")
        let afterTop = rail.value as? String ?? ""
        // Hold +8pt past rail.frame.maxX beside More and scrub upward.
        origin.withOffset(CGVector(dx: rail.frame.maxX + 8, dy: more.frame.midY))
            .press(forDuration: 0.45, thenDragTo: origin.withOffset(CGVector(dx: rail.frame.maxX + 8, dy: (back.frame.midY + more.frame.midY) / 2)), withVelocity: 200, thenHoldForDuration: 0.2)
        let movedMid = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value != %@", afterTop), object: rail)
        XCTAssertEqual(XCTWaiter().wait(for: [movedMid], timeout: 4), .completed, "scrub from trailing gutter beside More did nothing (\(afterTop))")
        // Tapping Back directly still navigates back.
        back.tap()
        XCTAssertTrue(row.waitForExistence(timeout: 10), "tapping Back stopped working")
    }

    /// A 3,000-item paged herdr session (600 turns, >40 old 60-item pages):
    /// holding near the top of the rail loads earlier pages and jumps there
    /// instead of silently stopping at page 40.
    func testHoldOnLongPagedSessionJumpsPastOldPageCap() throws {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN": "herdr",
            "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_HERDR_SPLIT": "1",
            "ALMA_DEV_HERDR_OPEN": "p4",
            "ALMA_DEV_HERDR_LONG": "3000",
            "ALMA_DEV_HERDR_LONG_RICH": "1",
            "ALMA_DEV_HERDR_LONG_TURNS": "0",
        ]
        app.launch()
        let rail = app.descendants(matching: .any).matching(identifier: "turnRail").firstMatch
        XCTAssertTrue(rail.waitForExistence(timeout: 30), "no rail on long session")
        sleep(3)
        let before = rail.value as? String ?? ""
        XCTAssertEqual(before, "600 / 600", "expected to start at the last turn, got \(before)")
        let origin = app.coordinate(withNormalizedOffset: .zero)
        origin.withOffset(CGVector(dx: rail.frame.maxX - 5, dy: rail.frame.minY + 50)).press(forDuration: 0.5)
        let moved = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value != %@", before), object: rail)
        XCTAssertEqual(XCTWaiter().wait(for: [moved], timeout: 15), .completed, "hold near top of 3,000-item session did not jump (\(before))")
        let after = rail.value as? String ?? ""
        let idx = Int(after.components(separatedBy: " / ").first ?? "") ?? 600
        XCTAssertLessThan(idx, 120, "expected jump near top of 600 turns, landed at \(after)")
    }

    private func launch(open: Bool, split: Bool = false) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p3", "ALMA_DEV_HERDR_RAIL": "1"]
        // RAILENV_<KEY>=v (TEST_RUNNER_RAILENV_… from xcodebuild): more launch env.
        for (k, v) in ProcessInfo.processInfo.environment where k.hasPrefix("RAILENV_") {
            app.launchEnvironment[String(k.dropFirst(8))] = v
        }
        if !open { app.launchEnvironment["ALMA_DEV_HERDR_OPEN"] = nil }
        if split { app.launchEnvironment["ALMA_DEV_HERDR_SPLIT"] = "1" }
        app.launch()
        return app
    }

    private func holdAlongTheRail(_ app: XCUIApplication) {
        let rail = app.descendants(matching: .any).matching(identifier: "turnRail").firstMatch
        XCTAssertTrue(rail.waitForExistence(timeout: 30), "no rail")
        sleep(3)
        let before = rail.value as? String ?? ""
        XCTAssertFalse(before.isEmpty, "the rail reads no place")
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        print("rail frame \(rail.frame) window \(app.windows.firstMatch.frame) value \(before)")
        // Along the rail, top to bottom: each hold lands somewhere else.
        var last = before
        for dy in [0.15, 0.5, 0.3] {
            rail.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: dy)).press(forDuration: 0.6)
            let moved = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value != %@", last), object: rail)
            let result = XCTWaiter().wait(for: [moved], timeout: 5)
            add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
            print("hold at \(dy): \(last) → \(rail.value as? String ?? "")")
            XCTAssertEqual(result, .completed, "a hold on the rail at \(dy) did not jump (\(last) → \(rail.value as? String ?? ""))")
            last = rail.value as? String ?? ""
            sleep(1)
        }
    }
}
