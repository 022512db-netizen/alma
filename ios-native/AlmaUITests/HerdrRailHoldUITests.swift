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
