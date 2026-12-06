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

    /// paged: the Computer page comes up as the chats list shows it (a
    /// sheet), and full screen is opened by its button, as on a phone; not
    /// the page at the root with full screen opened by a flag.
    private func launch(paged: Bool = false, churn: Bool = false, remount: Bool = false) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN_MOUSE": "touch", "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_SCREEN_WINDOWS": "window", "ALMA_DEV_SCREEN_VIDEO": "live",
        ]
        if paged {
            app.launchEnvironment["ALMA_DEV_SCREEN_PAGED"] = "1"
        } else {
            app.launchEnvironment["ALMA_DEV_SCREEN_FULL"] = "1"
        }
        if churn { app.launchEnvironment["ALMA_DEV_SCREEN_CHURN"] = "1" }
        if remount { app.launchEnvironment["ALMA_DEV_SCREEN_REMOUNT"] = "1" }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                "-screen.touchHintSeen", "YES", "-screen.mouseHintSeen", "YES"]
        app.launch()
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        sleep(2)
        let full = app.buttons["Full screen"].firstMatch
        if !ScreenFill.isFull(app), full.exists { finger(app, "Full screen", "opening full screen"); sleep(1) }
        XCTAssertTrue(ScreenFill.handle(app).waitForExistence(timeout: 10) || ScreenFill.isFull(app), "not full screen")
        return app
    }

    /// Down, held a moment, a couple of points of drift, up: as a thumb does.
    private func finger(_ app: XCUIApplication, _ label: String, _ what: String) {
        // The full page's bar waits behind its handle: down for its buttons.
        let b = ScreenFill.barButton(app, label)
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
            let picker = app.descendants(matching: .any)["screen.control.picker"].firstMatch
            XCTAssertTrue(picker.waitForExistence(timeout: 5), "Control did not open by finger \(how) (round \(round))")
            // On a phone it opened and was gone a moment later, again and
            // again (Discord: jym): it has to stay.
            sleep(3)
            XCTAssertTrue(picker.exists, "Control shut by itself \(how) (round \(round))")
            picker.buttons["Done"].firstMatch.tap()
            XCTAssertTrue(picker.waitForNonExistence(timeout: 3), "Done did not close Control \(how) (round \(round))")
            sleep(1)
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
        XCTAssertTrue(ScreenFill.barButton(app, "Show keys", timeout: 5).exists, "the keys did not start shut")
        finger(app, "Show keys", "opening the keys")
        XCTAssertTrue(app.buttons["Hide keys"].firstMatch.waitForExistence(timeout: 5), "Show keys did not open them")
        // Full screen is the only page: a new visit is the computer opened
        // again (the dev launch clears the keys' setting, so open it anew
        // in the same launch by leaving and coming back to the app).
        XCUIDevice.shared.press(.home)
        sleep(2)
        app.activate()
        XCTAssertTrue(app.buttons["Hide keys"].firstMatch.waitForExistence(timeout: 5) || ScreenFill.barButton(app, "Hide keys", timeout: 5).exists, "the keys were not as last left")
    }

    func testControlByFingerSideways() {
        let app = launch()
        finger(app, "Turn sideways", "turning sideways by finger")
        let f = app.windows.firstMatch.frame
        XCTAssertGreaterThan(f.width, f.height, "Turn sideways did not answer a finger")
        controlOpens(app, "sideways")
        finger(app, "Turn upright", "turning upright by finger")
    }

    /// As a phone gets there: the chats list's Computer sheet, its Full
    /// screen button, then Control upright and sideways (Discord: jym, on
    /// 202611251644: "全屏的时候「控制」还是打不开").
    func testControlByFingerPagedUpright() {
        let app = launch(paged: true)
        controlOpens(app, "paged upright")
    }

    func testControlByFingerPagedSideways() {
        let app = launch(paged: true)
        finger(app, "Turn sideways", "turning sideways by finger (paged)")
        let f = app.windows.firstMatch.frame
        XCTAssertGreaterThan(f.width, f.height, "Turn sideways did not answer a finger (paged)")
        controlOpens(app, "paged sideways")
    }

    /// The view under the page redraws all the time, as an agent's pane
    /// does while its agent writes (where the Computer page is opened from).
    func testControlByFingerPagedChurnUpright() {
        let app = launch(paged: true, churn: true)
        controlOpens(app, "paged, churning, upright")
    }

    func testControlByFingerPagedChurnSideways() {
        let app = launch(paged: true, churn: true)
        finger(app, "Turn sideways", "turning sideways by finger (paged, churning)")
        let f = app.windows.firstMatch.frame
        XCTAssertGreaterThan(f.width, f.height, "Turn sideways did not answer a finger (paged, churning)")
        controlOpens(app, "paged, churning, sideways")
    }

    /// The full page is taken down and put back right after each Control
    /// tap, as jym's connection log shows on his phone ("disappeared" then
    /// "appeared" 18 ms later): Control has to stay up through it.
    func testControlByFingerPagedRemountUpright() {
        let app = launch(paged: true, remount: true)
        controlOpens(app, "paged, re-mounted, upright")
    }

    func testControlByFingerPagedRemountSideways() {
        let app = launch(paged: true, remount: true)
        finger(app, "Turn sideways", "turning sideways by finger (paged, re-mounted)")
        let f = app.windows.firstMatch.frame
        XCTAssertGreaterThan(f.width, f.height, "Turn sideways did not answer a finger (paged, re-mounted)")
        controlOpens(app, "paged, re-mounted, sideways")
    }
}
