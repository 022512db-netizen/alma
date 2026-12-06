import XCTest

/// The full-screen Computer page on an iPhone held sideways: the rotate
/// button in the middle of the top bar turns the page upright (and back)
/// without the app going down (Discord: jym).
@MainActor
final class ScreenTurnButtonUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    private func launch(_ env: [String: String] = [:]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = env.merging([
            "ALMA_DEV_SCREEN_MOUSE": "touch", "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_SCREEN_FULL": "1", "ALMA_DEV_SCREEN_WINDOWS": "window",
        ]) { a, _ in a }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        sleep(2)
        // The stand-in Mac with window targets opens on the tab: go full.
        let full = app.buttons["Full screen"].firstMatch
        if !ScreenFill.isFull(app), full.exists { full.tap(); sleep(2) }
        return app
    }

    private func tap(_ app: XCUIApplication, _ label: String, _ what: String) {
        let b = ScreenFill.barButton(app, label)
        if !b.waitForExistence(timeout: 10) {
            let labels = app.buttons.allElementsBoundByIndex.map(\.label).joined(separator: " | ")
            XCTFail("no \(label) button (\(what)); buttons: \(labels)")
            return
        }
        b.tap()
        sleep(2)
        ScreenFill.hideBar(app)
        XCTAssertEqual(app.state, .runningForeground, "the app went down: \(what)")
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
    }

    private func isSideways(_ app: XCUIApplication) -> Bool {
        let f = app.windows.firstMatch.frame
        return f.width > f.height
    }

    /// Sideways, with no status bar above it, the close button keeps clear
    /// of the screen's rounded corner (it sat 6 points from the top edge).
    func testSidewaysCloseClearsCorner() throws {
        let app = launch()
        tap(app, "Turn sideways", "turning sideways")
        XCTAssertTrue(isSideways(app))
        let close = ScreenFill.barButton(app, "Close")
        XCTAssertTrue(close.waitForExistence(timeout: 10))
        let f = close.frame, w = app.windows.firstMatch.frame
        if let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("screen-sideways.png"))
        }
        XCTAssertGreaterThanOrEqual(f.minY - w.minY, 10, "close \(f) too near the top of \(w)")
        XCTAssertGreaterThanOrEqual(f.minX - w.minX, 20, "close \(f) too near the side of \(w)")
    }

    /// Turned by the button, then back by it, a few times.
    func testTurnButtonBothWays() { turnBothWays(launch()) }
    /// The same over live video (the Metal surface), as a real link draws it.
    func testTurnButtonBothWaysVideo() { turnBothWays(launch(["ALMA_DEV_SCREEN_VIDEO": "live"])) }

    private func turnBothWays(_ app: XCUIApplication) {
        for round in 0..<3 {
            tap(app, "Turn sideways", "turning sideways (round \(round))")
            XCTAssertTrue(isSideways(app), "still upright after Turn sideways (round \(round))")
            tap(app, "Turn upright", "turning upright (round \(round))")
            XCTAssertFalse(isSideways(app), "still sideways after Turn upright (round \(round))")
        }
    }

    /// The phone itself on its side, then the button.
    func testTurnUprightWithPhoneSideways() {
        let app = launch()
        XCUIDevice.shared.orientation = .landscapeLeft
        sleep(2)
        tap(app, "Turn upright", "turning upright with the phone sideways")
        XCUIDevice.shared.orientation = .portrait
        sleep(2)
        XCTAssertEqual(app.state, .runningForeground)
    }

    /// Sideways with the keys and the keyboard up, then the button.
    func testTurnUprightWithKeyboardUp() {
        let app = launch()
        tap(app, "Turn sideways", "turning sideways")
        tap(app, "Show keys", "showing the keys sideways")
        let kb = app.buttons["Show Keyboard"].firstMatch
        if kb.waitForExistence(timeout: 5) { kb.tap(); sleep(2) }
        XCTAssertEqual(app.state, .runningForeground, "the app went down opening the keyboard sideways")
        tap(app, "Turn upright", "turning upright with the keyboard up")
        tap(app, "Turn sideways", "turning sideways again with the keyboard up")
    }

    /// Sideways, the other buttons of the top bar: the target picker and
    /// the pointer.
    func testOtherButtonsSideways() {
        let app = launch(["ALMA_DEV_SCREEN_VIDEO": "live"])
        tap(app, "Turn sideways", "turning sideways")
        tap(app, "Control", "opening the target picker sideways")
        let done = app.buttons["Done"].firstMatch
        if done.waitForExistence(timeout: 5) { done.tap(); sleep(2) }
        tap(app, "Mouse mode", "mouse mode sideways")
        tap(app, "Mouse mode", "mouse mode off sideways")
        tap(app, "Turn upright", "turning upright")
    }

    /// Sideways, the Control picker opened and closed a few times: the
    /// page stays up and sideways under it and after it (Discord: jym).
    func testControlPickerSidewaysRepeatedly() {
        let app = launch(["ALMA_DEV_SCREEN_VIDEO": "live"])
        tap(app, "Turn sideways", "turning sideways")
        for round in 0..<3 {
            tap(app, "Control", "opening the target picker sideways (round \(round))")
            XCTAssertTrue(isSideways(app), "the page turned upright under the picker (round \(round))")
            let done = app.buttons["Done"].firstMatch
            XCTAssertTrue(done.waitForExistence(timeout: 5), "no picker (round \(round))")
            done.tap()
            sleep(2)
            XCTAssertEqual(app.state, .runningForeground, "the app went down closing the picker (round \(round))")
            XCTAssertTrue(isSideways(app), "the page is upright after the picker (round \(round))")
        }
        tap(app, "Turn upright", "turning upright")
    }
}
