import XCTest

/// The computer's screen is only ever full screen (2026-12-07:
/// "远程桌面只能有全屏模式，不能有其他模式"). It used to open on a Computer page
/// with a Full screen button, and on an iPhone Duo the full page kept going
/// back down to that page by itself (2026-12-01 04:35, 12-02 05:20 and
/// 19:05, 12-03 17:08, 12-07 05:37). Now it opens full and there is no
/// other page for it to go back to: here it comes up full, stays up through
/// whatever took it down before, and its close leaves the computer. Shots
/// go to DESIGN_SHOTS_DIR when it is set.
@MainActor
final class ScreenFullStaysUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func save(_ name: String) {
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        guard let dir else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation
            .write(to: URL(fileURLWithPath: dir).appendingPathComponent("fullstays-\(name).png"))
    }

    /// The computer, opened as the chats list opens it.
    private func open(_ extra: [String: String] = [:], sideways: Bool = false) -> XCUIApplication {
        XCUIDevice.shared.orientation = sideways ? .landscapeLeft : .portrait
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_PHONE_DISPLAY": "1",
                                 "ALMA_DEV_SCREEN_PAGED": "1", "ALMA_DEV_SCREEN_MOUSE": "cursor"]
            .merging(extra) { $1 }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-screen.fitPhone", "YES",
                                "-screen.mouseHintSeen", "YES", "-screen.touchHintSeen", "YES"]
        app.launch()
        // Again once it is up: set before launch alone, a sim can come up upright.
        XCUIDevice.shared.orientation = sideways ? .landscapeLeft : .portrait
        return app
    }

    /// It comes up full, with no page of any other kind on the way, and
    /// stays up for `seconds`, never going down once.
    private func holds(_ app: XCUIApplication, _ name: String, seconds: Double = 4) {
        let bar = ScreenFill.fullPage(app)
        XCTAssertTrue(bar.waitForExistence(timeout: 15), "the computer did not open full screen")
        save("\(name)-opened")
        var gone = 0
        var was = true
        for i in 0..<Int(seconds * 4) {
            usleep(250_000)
            let now = bar.exists
            if !now, was { gone += 1; save("\(name)-gone-\(gone)") }
            was = now
            XCTAssertFalse(app.buttons["Full screen"].exists, "a page with a Full screen button showed at \(Double(i + 1) * 0.25)s")
        }
        save("\(name)-held")
        XCTAssertEqual(gone, 0, "the full screen went away by itself \(gone) times")
        XCTAssertTrue(bar.exists, "the full screen is not up")
    }

    private func check(sideways: Bool, mouse: Bool, shaken: Bool = false) {
        var env = ["ALMA_DEV_SCREEN_MOUSE": mouse ? "cursor" : "touch"]
        if shaken {
            // The list under the page flips compact and back, and redraws
            // ten times a second, as an opened-out Duo's does.
            env["ALMA_DEV_SCREEN_PAGED"] = "narrow"
            env["ALMA_DEV_SCREEN_CHURN"] = "1"
        }
        let app = open(env, sideways: sideways)
        if sideways {
            _ = ScreenFill.fullPage(app).waitForExistence(timeout: 15)
            let f = app.windows.firstMatch.frame
            XCTAssertGreaterThan(f.width, f.height, "the phone never turned sideways")
        }
        holds(app, "\(sideways ? "side" : "up")-\(mouse ? "mouse" : "touch")\(shaken ? "-shaken" : "")")
        app.terminate()
    }

    func testSidewaysMouseStays() { check(sideways: true, mouse: true) }
    func testSidewaysTouchStays() { check(sideways: true, mouse: false) }
    func testUprightMouseStays() { check(sideways: false, mouse: true) }
    func testSidewaysStaysWhileTheListShakes() { check(sideways: true, mouse: true, shaken: true) }

    /// An opened-out Duo lying a few degrees short of flat, its hinge angle
    /// jittering (2026-12-02 05:20), then one held part way, wandering
    /// 150–170° (19:05): the hinge never takes the full screen down.
    func testAJitteringHingeLeavesItUp() {
        holds(open(["ALMA_DEV_SCREEN_FOLD_CYCLE": "jitter"]), "jitter", seconds: 14)
    }

    func testAWanderingHingeLeavesItUp() {
        holds(open(["ALMA_DEV_SCREEN_FOLD_CYCLE": "wobble"]), "wobble", seconds: 16)
    }

    /// A folded iPhone Duo, on its outer display with the bar standing along
    /// the right edge (2026-12-02 19:05, 12-07 05:37). Run on a Duo
    /// simulator whose inner display is off; elsewhere it is the upright check.
    func testOuterDisplayHolds() {
        let app = open(["ALMA_DEV_ORIENTATION": "landscape-left"])
        XCUIDevice.shared.orientation = .portrait
        holds(app, "outer", seconds: 6)
        app.terminate()
    }

    /// Close leaves the computer: no page is left behind it.
    func testCloseLeavesTheComputer() {
        let app = open()
        holds(app, "close", seconds: 1)
        XCTAssertTrue(ScreenFill.barButton(app, "Close").exists, "no Close")
        ScreenFill.barButton(app, "Close").tap()
        XCTAssertTrue(app.staticTexts["screen.left"].waitForExistence(timeout: 5), "the computer is still open")
        XCTAssertFalse(ScreenFill.fullPage(app).exists, "the full screen is still up")
        XCTAssertFalse(app.buttons["Full screen"].exists, "a Computer page was left behind")
        save("close-left")
        app.terminate()
    }

    /// The keys bar with the phone's keyboard up: one dark panel, every key
    /// the same fill (the modifiers were grey and see-through beside solid
    /// keys over a light desktop, 2026-12-02).
    func testKeysPanelOverTheKeyboard() {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN_MOUSE": "touch", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_FULL": "1",
        ]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        sleep(2)
        _ = ScreenFill.tapBar(app, "Show keys", timeout: 3)
        let show = app.buttons["Show Keyboard"].firstMatch
        XCTAssertTrue(show.waitForExistence(timeout: 10), "no keyboard button")
        save("keys-panel-down")
        show.tap()
        sleep(2)
        save("keys-panel-up")
        XCTAssertTrue(app.otherElements["screen.keysBar"].firstMatch.exists, "no keys bar with the keyboard up")
    }
}
