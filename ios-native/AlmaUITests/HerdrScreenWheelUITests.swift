import XCTest

/// A full-screen Claude Code keeps no lines above its screen, so a swipe on
/// its terminal turns the wheel in the pane; the stand-in Mac counts the
/// turns as "wheel ↑n ↓m". A pane with history still scrolls on the phone.
final class HerdrScreenWheelUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func open(fullscreen: Bool) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1",
                                 "ALMA_DEV_HERDR_FULLSCREEN": fullscreen ? "1" : "0"]
        app.launch()
        let toScreen = app.buttons["Show screen"].firstMatch
        XCTAssertTrue(toScreen.waitForExistence(timeout: 30))
        toScreen.tap()
        XCTAssertTrue(shows(app, "Do you want to proceed?", timeout: 15))
        // The keyboard comes up on arrival; the swipe goes over the screen.
        sleep(5)
        return app
    }

    private func shows(_ app: XCUIApplication, _ text: String, timeout: TimeInterval = 8) -> Bool {
        app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", text)).firstMatch
            .waitForExistence(timeout: timeout)
    }

    func testSwipeTurnsAFullScreenAgentsWheel() throws {
        let app = open(fullscreen: true)
        let screen = app.scrollViews.firstMatch
        let from = screen.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.15))
        from.press(forDuration: 0.05, thenDragTo: screen.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.45)))
        XCTAssertTrue(shows(app, "wheel ↑"), "a swipe down sent no wheel-up")
        XCTAssertFalse(shows(app, "wheel ↑0", timeout: 1))
        from.press(forDuration: 0.05, thenDragTo: screen.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: -0.15)))
        XCTAssertFalse(shows(app, "↓0", timeout: 4), "a swipe up sent no wheel-down")
    }

    func testPaneWithHistoryKeepsItsOwnScroll() throws {
        let app = open(fullscreen: false)
        let screen = app.scrollViews.firstMatch
        screen.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.15))
            .press(forDuration: 0.05, thenDragTo: screen.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.45)))
        XCTAssertFalse(shows(app, "wheel", timeout: 5), "a pane with history got wheel turns typed into it")
    }
}
