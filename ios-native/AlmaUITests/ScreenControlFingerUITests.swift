import XCTest

/// The full-screen Computer page's top bar answers a finger, upright and
/// sideways: Control opens its picker, and the other buttons act (Discord:
/// jym, "全屏的时候依旧没办法点这个中间的按钮", "竖屏状态全屏也无法呼出「控制」").
/// A finger is not XCUITest's tap: it lands, stays a moment and moves a
/// point or two. The bar's glass tracked that touch on its own (interactive
/// glass), and the button under it never got the tap — on the Screen tab,
/// where Control wears no glass, it always opened.
@MainActor
final class ScreenControlFingerUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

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
        let full = app.buttons["Full screen"].firstMatch
        if !app.buttons["Turn sideways"].firstMatch.exists, full.exists { full.tap(); sleep(2) }
        XCTAssertTrue(app.buttons["Turn sideways"].firstMatch.waitForExistence(timeout: 10), "not full screen")
        return app
    }

    /// Down, held a moment, a couple of points of drift, up: as a thumb does.
    private func finger(_ app: XCUIApplication, _ label: String, _ what: String) {
        let b = app.buttons[label].firstMatch
        XCTAssertTrue(b.waitForExistence(timeout: 10), "no \(label) button (\(what))")
        let start = b.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        let end = start.withOffset(CGVector(dx: 3, dy: 2))
        start.press(forDuration: 0.15, thenDragTo: end)
        sleep(2)
        XCTAssertEqual(app.state, .runningForeground, "the app went down: \(what)")
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.lifetime = .keepAlways
        add(a)
    }

    private func controlOpens(_ app: XCUIApplication, _ how: String) {
        for round in 0..<2 {
            finger(app, "Control", "Control by finger \(how) (round \(round))")
            let done = app.buttons["Done"].firstMatch
            XCTAssertTrue(done.waitForExistence(timeout: 5), "Control did not open by finger \(how) (round \(round))")
            done.tap()
            sleep(2)
        }
    }

    func testControlByFingerUpright() {
        let app = launch()
        controlOpens(app, "upright")
        // The keys start shut, every way up.
        finger(app, "Show keys", "showing the keys by finger upright")
        XCTAssertTrue(app.buttons["Hide keys"].firstMatch.waitForExistence(timeout: 5), "Show keys did not answer a finger")
    }

    func testKeysRememberedAcrossVisits() {
        let app = launch()
        XCTAssertTrue(app.buttons["Show keys"].firstMatch.waitForExistence(timeout: 5), "the keys did not start shut")
        finger(app, "Show keys", "opening the keys")
        XCTAssertTrue(app.buttons["Hide keys"].firstMatch.waitForExistence(timeout: 5), "Show keys did not open them")
        finger(app, "Close", "leaving the full-screen page")
        finger(app, "Full screen", "coming back to it")
        XCTAssertTrue(app.buttons["Hide keys"].firstMatch.waitForExistence(timeout: 5), "the keys were not as last left")
    }

    func testControlByFingerSideways() {
        let app = launch()
        finger(app, "Turn sideways", "turning sideways by finger")
        let f = app.windows.firstMatch.frame
        XCTAssertGreaterThan(f.width, f.height, "Turn sideways did not answer a finger")
        controlOpens(app, "sideways")
        finger(app, "Turn upright", "turning upright by finger")
    }
}
