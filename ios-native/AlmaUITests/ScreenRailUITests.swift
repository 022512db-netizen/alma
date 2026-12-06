import XCTest

/// A folded iPhone Duo's outer display keeps the system's status in a
/// column down the right edge (stood in for by ALMA_DEV_SCREEN_SIDE_BAR):
/// the full page's controls go down that column as Yosei's do (recording,
/// 2026-12-07 05:39), the picture keeps clear of it, and the app in front
/// opens into a column of apps. Shots go to DESIGN_SHOTS_DIR when it is set.
@MainActor
final class ScreenRailUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func save(_ name: String) {
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation
            .write(to: URL(fileURLWithPath: dir).appendingPathComponent("rail-\(name).png"))
    }

    private func launch(side: Int?) -> XCUIApplication {
        XCUIDevice.shared.orientation = .portrait
        let app = XCUIApplication()
        var env = ["ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_FULL": "1", "ALMA_DEV_SCREEN_WINDOWS": "window",
                   "ALMA_DEV_SCREEN_PHONE_DISPLAY": "1", "ALMA_DEV_SCREEN_MOUSE": "cursor"]
        if let side { env["ALMA_DEV_SCREEN_SIDE_BAR"] = "\(side)" }
        app.launchEnvironment = env
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-screen.fitPhone", "YES",
                                "-screen.mouseHintSeen", "YES", "-screen.touchHintSeen", "YES"]
        app.launch()
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        sleep(3)
        return app
    }

    func testTheRailGoesDownTheSideColumn() {
        let app = launch(side: 76)
        let rail = app.otherElements["screen.rail"].firstMatch
        XCTAssertTrue(rail.waitForExistence(timeout: 10), "no rail beside the picture")
        save("rest")
        let w = app.windows.firstMatch.frame
        let r = rail.frame
        XCTAssertGreaterThanOrEqual(r.minX, w.maxX - 76 - 0.5, "the rail \(r) is not in the side column of \(w)")
        XCTAssertGreaterThan(r.minY, w.midY - r.height, "the rail \(r) runs up into the status at the column's top")
        let stage = app.otherElements["screen.stage"].firstMatch.frame
        XCTAssertLessThanOrEqual(stage.maxX, w.maxX - 76 + 1, "the picture \(stage) runs under the column of \(w)")
        // The bar's own keyboard button is the rail's: no corner button.
        XCTAssertFalse(app.buttons["screen.keyboardButton"].exists, "the corner keyboard button is still there")

        // The app in front opens into a column of apps.
        let apps = rail.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Apps'")).firstMatch
        XCTAssertTrue(apps.waitForExistence(timeout: 10), "no app in front on the rail")
        apps.tap()
        sleep(1)
        save("apps")
        XCTAssertTrue(rail.buttons["Close"].firstMatch.waitForExistence(timeout: 3), "the apps did not open")
        rail.buttons["Close"].firstMatch.tap()
        sleep(1)

        // The keyboard button brings the keys and the keyboard.
        let kb = app.buttons["screen.rail.keyboard"].firstMatch
        XCTAssertTrue(kb.exists, "no keyboard on the rail")
        kb.tap()
        sleep(2)
        save("keys")
        XCTAssertTrue(app.otherElements["screen.keysBar"].firstMatch.exists, "the rail's keyboard brought no keys")
        // The row over the keyboard has the rail's buttons; the rail steps
        // aside rather than stand half under the keyboard.
        if app.keyboards.firstMatch.exists {
            XCTAssertFalse(app.otherElements["screen.rail"].firstMatch.exists, "the rail stays under the keyboard")
        }

        // More holds Close, as the bar waits behind its handle.
        let more = app.buttons["screen.more"].firstMatch
        if app.keyboards.firstMatch.exists, app.buttons["screen.keyboardToggle"].exists {
            app.buttons["screen.keyboardToggle"].firstMatch.tap()
            sleep(1)
        }
        XCTAssertTrue(rail.waitForExistence(timeout: 3), "the rail did not come back with the keyboard down")
        save("keys-down")
        XCTAssertTrue(more.waitForExistence(timeout: 3), "no More on the rail")
        more.tap()
        XCTAssertTrue(app.buttons["Close"].firstMatch.waitForExistence(timeout: 3), "no Close in More")
        save("more")
        app.terminate()
    }

    /// Without the column (any phone upright), no rail: the bar as it was.
    func testNoRailWithoutTheColumn() {
        let app = launch(side: nil)
        XCTAssertFalse(app.otherElements["screen.rail"].firstMatch.exists, "a rail with no side column")
        XCTAssertTrue(ScreenFill.handle(app).exists || ScreenFill.isFull(app), "not the full page")
        save("none")
        app.terminate()
    }
}
