import XCTest

/// A window's picture froze after a few switches in full screen, and
/// picking the same window again in Control did nothing (Discord: jym).
/// Picking the window or desktop shown has to start its picture over:
/// the stage's value counts the stand-in video links (DEBUG).
@MainActor
final class ScreenRepickUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func launch() -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN_MOUSE": "touch", "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_SCREEN_FULL": "1", "ALMA_DEV_SCREEN_WINDOWS": "window",
            "ALMA_DEV_SCREEN_VIDEO": "live",
        ]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                "-screen.touchHintSeen", "YES", "-screen.mouseHintSeen", "YES"]
        app.launch()
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        sleep(2)
        return app
    }

    private func stage(_ app: XCUIApplication) -> XCUIElement { app.otherElements["screen.stage"].firstMatch }

    private func waitForLink(_ app: XCUIApplication, _ n: Int, timeout: TimeInterval, _ what: String) {
        let want = "video link \(n)"
        let done = expectation(for: NSPredicate(format: "value == %@ OR value BEGINSWITH %@", want, want + " "), evaluatedWith: stage(app))
        let result = XCTWaiter().wait(for: [done], timeout: timeout)
        XCTAssertEqual(result, .completed, "\(what): stage is \(stage(app).value as? String ?? "nil"), wanted \(want)")
    }

    private func pick(_ app: XCUIApplication, _ label: String) {
        let control = app.buttons["Control"].firstMatch
        XCTAssertTrue(control.waitForExistence(timeout: 10), "no Control button")
        control.tap()
        let picker = app.descendants(matching: .any)["screen.control.picker"].firstMatch
        XCTAssertTrue(picker.waitForExistence(timeout: 5), "Control did not open")
        let card = picker.buttons[label].firstMatch
        XCTAssertTrue(card.waitForExistence(timeout: 5), "no \(label) in Control")
        card.tap()
        XCTAssertTrue(picker.waitForNonExistence(timeout: 3), "picking \(label) did not close Control")
    }

    func testPickingShownWindowStartsOver() {
        let app = launch()
        pick(app, "Xcode, Alma — ScreenLiveView.swift")
        waitForLink(app, 1, timeout: 10, "the window's first link")
        sleep(1)
        pick(app, "Xcode, Alma — ScreenLiveView.swift")
        waitForLink(app, 2, timeout: 10, "the window shown, picked again, did not start over")
        XCTAssertEqual(app.state, .runningForeground)
    }
}
