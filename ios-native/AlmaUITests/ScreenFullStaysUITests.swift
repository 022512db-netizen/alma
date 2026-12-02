import XCTest

/// Full screen opened from the Computer page stays open. On an opened-out
/// iPhone Duo held sideways, "Fit to phone screen" on, the full page came up
/// and went away again by itself a moment later, every time (screen
/// recording, 2026-12-01 04:35): it hung off a chain of presentations (the
/// chats list's cover, then its own), and a rebuild along it took the page's
/// state. Shots go to DESIGN_SHOTS_DIR when it is set.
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

    private func check(sideways: Bool, mouse: Bool, shaken: Bool = false) {
        XCUIDevice.shared.orientation = sideways ? .landscapeLeft : .portrait
        let app = XCUIApplication()
        var env = ["ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_PHONE_DISPLAY": "1", "ALMA_DEV_SCREEN_PAGED": "1"]
        env["ALMA_DEV_SCREEN_MOUSE"] = mouse ? "cursor" : "touch"
        if shaken {
            // The list under the page flips compact and back, and redraws
            // ten times a second, as an opened-out Duo's does.
            env["ALMA_DEV_SCREEN_PAGED"] = "narrow"
            env["ALMA_DEV_SCREEN_CHURN"] = "1"
        }
        app.launchEnvironment = env
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                "-screen.fitPhone", "YES",
                                "-screen.mouseHintSeen", "YES", "-screen.touchHintSeen", "YES"]
        app.launch()
        // Again once it is up: set before launch alone, a sim can come up upright.
        XCUIDevice.shared.orientation = sideways ? .landscapeLeft : .portrait
        let full = app.buttons["Full screen"]
        XCTAssertTrue(full.waitForExistence(timeout: 15), "no Full screen button")
        if sideways {
            let f = app.windows.firstMatch.frame
            XCTAssertGreaterThan(f.width, f.height, "the phone never turned sideways")
        }
        // Let the page's own display settle first, as a real Mac's has.
        sleep(2)
        save("\(sideways ? "side" : "up")-\(mouse ? "mouse" : "touch")-page")
        full.tap()
        let bar = app.otherElements["screen.topBar"]
        XCTAssertTrue(bar.waitForExistence(timeout: 5), "the full page never came up")
        save("\(sideways ? "side" : "up")-\(mouse ? "mouse" : "touch")-opened")
        // Where the Computer page fills the screen (a cover), the full page is
        // drawn over it in place; where it is a sheet, presented as a cover.
        print("fullstays: in place = \(app.staticTexts["screen.fullInPlace"].exists)")
        // It went away by itself within half a second; give it four.
        for i in 0..<8 {
            usleep(500_000)
            XCTAssertTrue(bar.exists, "the full page went away by itself after \(Double(i + 1) * 0.5)s")
        }
        save("\(sideways ? "side" : "up")-\(mouse ? "mouse" : "touch")-held")
        app.terminate()
    }

    /// An opened-out Duo lying a few degrees short of flat: its hinge angle
    /// jitters there, and the full page came up and went again several
    /// times a second (screen recording, 2026-12-02 05:20). It must not
    /// come up at all.
    func testAHingeJitteringShortOfFlatLeavesThePage() {
        XCUIDevice.shared.orientation = .portrait
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_PAGED": "1",
                                 "ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_FOLD_CYCLE": "jitter"]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                "-screen.mouseHintSeen", "YES", "-screen.touchHintSeen", "YES"]
        app.launch()
        XCTAssertTrue(app.buttons["Full screen"].waitForExistence(timeout: 15), "no Full screen button")
        let bar = app.otherElements["screen.topBar"]
        // The jitter runs from 4s after the page watches the hinge, for 10s.
        for i in 0..<28 {
            usleep(500_000)
            if bar.exists { save("jitter-opened") }
            XCTAssertFalse(bar.exists, "the full page came up by itself after \(Double(i + 1) * 0.5)s")
        }
        save("jitter-held")
        app.terminate()
    }

    /// An open Duo held in a hand or propped part way, its hinge wandering
    /// 150–170° (screen recording, 2026-12-02 19:05): the full page came up
    /// and went several times a second. It may come up once with the first
    /// rise; once gone, it stays gone.
    func testAWanderingHingeBringsThePageUpOnceAtMost() {
        XCUIDevice.shared.orientation = .portrait
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_PAGED": "1",
                                 "ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_FOLD_CYCLE": "wobble"]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                "-screen.mouseHintSeen", "YES", "-screen.touchHintSeen", "YES"]
        app.launch()
        XCTAssertTrue(app.buttons["Full screen"].waitForExistence(timeout: 15), "no Full screen button")
        let bar = app.otherElements["screen.topBar"]
        // The wobble runs from 4s after the page watches the hinge, for 12s.
        var was = false
        var ups = 0
        for _ in 0..<72 {
            usleep(250_000)
            let now = bar.exists
            if now, !was { ups += 1; save("wobble-up-\(ups)") }
            was = now
        }
        save("wobble-end")
        XCTAssertLessThanOrEqual(ups, 1, "the full page came up \(ups) times by itself")
        app.terminate()
    }

    func testSidewaysMouseStays() { check(sideways: true, mouse: true) }
    func testSidewaysTouchStays() { check(sideways: true, mouse: false) }
    func testUprightMouseStays() { check(sideways: false, mouse: true) }
    func testSidewaysStaysWhileTheListShakes() { check(sideways: true, mouse: true, shaken: true) }

    /// The keys bar on the full page with the phone's keyboard up: one
    /// dark panel, every key the same fill (the modifiers were grey and
    /// see-through beside solid keys over a light desktop, 2026-12-02).
    func testKeysPanelOverTheKeyboard() {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN_MOUSE": "touch", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_FULL": "1",
        ]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        sleep(2)
        let keys = app.buttons["Show keys"].firstMatch
        if keys.waitForExistence(timeout: 3) { keys.tap(); sleep(1) }
        let show = app.buttons["Show Keyboard"].firstMatch
        XCTAssertTrue(show.waitForExistence(timeout: 10), "no keyboard button")
        save("keys-panel-down")
        show.tap()
        sleep(2)
        save("keys-panel-up")
        XCTAssertTrue(app.otherElements["screen.keysBar"].firstMatch.exists, "no keys bar with the keyboard up")
    }
}
