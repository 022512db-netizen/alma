import XCTest

/// The full-screen Computer page zoomed by a pinch, upright and sideways,
/// then the top bar's buttons: the app stays up (Discord: jym, "放大屏幕就直接
/// 出现这个问题" — zooming the screen crashed it).
@MainActor
final class ScreenZoomUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    private func launch(_ env: [String: String] = [:]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = env.merging([
            "ALMA_DEV_SCREEN_MOUSE": "touch", "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_SCREEN_FULL": "1", "ALMA_DEV_SCREEN_WINDOWS": "window",
            "ALMA_DEV_SCREEN_VIDEO": "live",
        ]) { a, _ in a }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        sleep(2)
        let full = app.buttons["Full screen"].firstMatch
        if !ScreenFill.isFull(app), full.exists { full.tap(); sleep(2) }
        return app
    }

    private func alive(_ app: XCUIApplication, _ what: String) {
        XCTAssertEqual(app.state, .runningForeground, "the app went down: \(what)")
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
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
        alive(app, what)
    }

    private func pinch(_ app: XCUIApplication, _ scale: CGFloat, _ what: String) {
        let stage = app.otherElements["screen.stage"].firstMatch
        XCTAssertTrue(stage.waitForExistence(timeout: 10), "no stage (\(what))")
        stage.pinch(withScale: scale, velocity: scale > 1 ? 3 : -3)
        sleep(2)
        alive(app, what)
    }

    func testPinchUpright() {
        let app = launch()
        for round in 0..<2 {
            pinch(app, 2.5, "zooming in upright (round \(round))")
            pinch(app, 0.4, "zooming out upright (round \(round))")
        }
    }

    func testPinchSidewaysThenButtons() {
        let app = launch()
        tap(app, "Turn sideways", "turning sideways")
        pinch(app, 2.5, "zooming in sideways")
        let one = app.buttons["1×"].firstMatch
        if one.waitForExistence(timeout: 3) { one.tap(); sleep(2); alive(app, "1× sideways") }
        pinch(app, 2.5, "zooming in sideways again")
        tap(app, "Control", "opening the target picker zoomed in sideways")
        let done = app.buttons["Done"].firstMatch
        XCTAssertTrue(done.waitForExistence(timeout: 5), "Control did not open zoomed in sideways")
        done.tap(); sleep(2)
        alive(app, "closing the picker zoomed in sideways")
        tap(app, "Show keys", "showing the keys zoomed in sideways")
        pinch(app, 2, "zooming with the keys up sideways")
        tap(app, "Turn upright", "turning upright zoomed in")
        pinch(app, 2.5, "zooming in upright after the turn")
    }

    /// Zoomed in, the top bar's Control still opens its picker, upright and
    /// sideways, and again after the picker closed (Discord: jym, "控制台还是
    /// 点不开" — full screen only).
    func testControlOpensZoomed() {
        let app = launch()
        for sideways in [false, true] {
            let how = sideways ? "sideways" : "upright"
            if sideways { tap(app, "Turn sideways", "turning sideways") }
            pinch(app, 2.5, "zooming in \(how)")
            for round in 0..<2 {
                tap(app, "Control", "opening Control zoomed in \(how) (round \(round))")
                let done = app.buttons["Done"].firstMatch
                XCTAssertTrue(done.waitForExistence(timeout: 5), "Control did not open zoomed in \(how) (round \(round))")
                done.tap(); sleep(2)
                XCTAssertFalse(app.navigationBars["Control"].exists, "the picker stayed up (\(how), round \(round))")
            }
        }
    }

    func testPinchWithPhoneSideways() {
        let app = launch()
        XCUIDevice.shared.orientation = .landscapeLeft
        sleep(2)
        pinch(app, 2.5, "zooming in with the phone sideways")
        pinch(app, 0.4, "zooming out with the phone sideways")
        XCUIDevice.shared.orientation = .portrait
        sleep(2)
        alive(app, "turning the phone upright after zooming")
    }
}
