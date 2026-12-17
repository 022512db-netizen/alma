import XCTest

/// The full-screen page's keys as Yosei's (recordings, 2026-12-07): the
/// Mac's focus going into a field never raises the keyboard on its own;
/// tapping the corner keyboard button brings the keyboard and the keys
/// row up together; the row's apps open into all of them and switch; the
/// small screen at its end shows the other end of the picture above the
/// keyboard. Shots go to DESIGN_SHOTS_DIR.
@MainActor
final class ScreenQuickRowUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }

    private func shot(_ name: String) {
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation
            .write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    private func launch(phoneShaped: Bool, fieldFocusAfter: String? = nil) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN_MOUSE": "touch", "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_SCREEN_FULL": "1", "ALMA_DEV_SCREEN_WINDOWS": "desktop",
        ]
        if let fieldFocusAfter { app.launchEnvironment["ALMA_DEV_SCREEN_FIELD_FOCUS"] = fieldFocusAfter }
        if phoneShaped { app.launchEnvironment["ALMA_DEV_SCREEN_PHONE_DISPLAY"] = "1" }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-screen.keysShown", "NO",
                                "-screen.fitPhone", phoneShaped ? "YES" : "NO",
                                "-screen.touchHintSeen", "YES", "-screen.mouseHintSeen", "YES"]
        app.launch()
        return app
    }

    /// The Mac's display made at the phone's shape: the keyboard covers
    /// the picture's lower part, the bottom shows above it (no click
    /// said otherwise), and the small screen flips to the top and back.
    func testTheEndSwitchOverAPhoneShapedScreen() {
        let app = launch(phoneShaped: true)
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        let open = app.buttons["screen.keyboardButton"].firstMatch
        XCTAssertTrue(open.waitForExistence(timeout: 6), "no floating keyboard button")
        open.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 10), "keyboard button brought no keyboard")
        let end = app.buttons["screen.keyboardEnd"].firstMatch
        XCTAssertTrue(end.waitForExistence(timeout: 6), "the keyboard covers the picture but there is no end switch")
        sleep(1)
        XCTAssertEqual(end.label, "Show Top of Screen", "the bottom first")
        shot("end-0-bottom")
        end.tap()
        sleep(1)
        XCTAssertEqual(end.label, "Show Bottom of Screen")
        shot("end-1-top")
        end.tap()
        sleep(1)
        shot("end-2-bottom")
    }

    /// The full page shows a Close in the corner, above the keyboard
    /// button, with the bar put away, and it closes the page: an open Duo
    /// showed the picture with no way out to be seen (photo, 2026-12-10).
    func testCornerCloseLeaves() {
        let app = launch(phoneShaped: true)
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        let close = app.buttons["screen.floatingClose"].firstMatch
        let keys = app.buttons["screen.keyboardButton"].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 6) && close.isHittable, "no Close in sight")
        XCTAssertTrue(keys.waitForExistence(timeout: 6), "no floating keyboard button")
        XCTAssertLessThan(close.frame.maxY, keys.frame.minY, "Close is not above the keyboard button")
        XCTAssertEqual(close.frame.minX, keys.frame.minX, accuracy: 1, "Close and the keyboard button don't line up")
        shot("corner-close")
        close.tap()
        let gone = NSPredicate(format: "exists == false")
        expectation(for: gone, evaluatedWith: app.otherElements["screen.stage"].firstMatch)
        waitForExpectations(timeout: 6)
    }

    func testKeyboardStaysDownOnFocusAndOpensByHand() {
        let app = launch(phoneShaped: false, fieldFocusAfter: "1")
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        let apps = app.descendants(matching: .any)["screen.apps"].firstMatch
        XCTAssertFalse(apps.exists, "the keys are put away at the start")
        shot("row-0-rest")

        // A focus event from the Mac never raises the keyboard automatically.
        XCTAssertFalse(app.keyboards.firstMatch.waitForExistence(timeout: 4), "a field on the Mac raised the keyboard automatically")
        XCTAssertFalse(apps.exists, "the keys row appeared without a tap")

        // Opening by hand brings the keyboard and the row on it.
        let open = app.buttons["screen.keyboardButton"].firstMatch
        XCTAssertTrue(open.waitForExistence(timeout: 3), "no floating keyboard button")
        open.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 10), "keyboard button brought no keyboard")
        XCTAssertTrue(apps.waitForExistence(timeout: 3), "the keyboard came up without the row")
        sleep(1)
        shot("row-1-keyboard")
        let keyboard = app.keyboards.firstMatch.frame
        let row = apps.frame
        XCTAssertLessThanOrEqual(row.maxY, keyboard.minY + 1, "the row \(row) is not over the keyboard \(keyboard)")

        // Browser in front (Safari): back and forward.
        XCTAssertTrue(app.buttons["Back"].exists, "no Back for the browser in front")

        // The small screen flips the end in sight.
        let end = app.buttons["screen.keyboardEnd"].firstMatch
        if end.waitForExistence(timeout: 3) {
            let before = end.label
            end.tap()
            sleep(1)
            XCTAssertNotEqual(end.label, before, "the end switch did not flip")
            shot("row-2-flipped")
            end.tap()
        } else {
            print("quick-row: the picture fits above the keyboard, no end switch")
        }

        // The apps open into all of them; one picked comes forward.
        apps.tap()
        let notes = app.buttons["Notes"].firstMatch
        XCTAssertTrue(notes.waitForExistence(timeout: 3), "the apps did not open")
        sleep(1)
        shot("row-3-apps")
        notes.tap()
        XCTAssertTrue(notes.waitForNonExistence(timeout: 3), "picking an app did not close the row of apps")
        XCTAssertTrue(app.buttons["Spotlight"].waitForExistence(timeout: 3), "Notes in front: the everyday keys")
        shot("row-4-notes")

        // With -screen.keysShown NO pinned by the launch argument, closing
        // the keyboard puts the row away with it.
        app.buttons["screen.keyboardToggle"].firstMatch.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForNonExistence(timeout: 3), "the keyboard stayed")
        XCTAssertTrue(apps.waitForNonExistence(timeout: 3), "the row stayed without the keyboard it came with")
        shot("row-5-away")
    }

    /// The middle quick-keys strip scrolls horizontally only — never downward —
    /// even when its full-screen cover is presented inside a `.refreshable` host
    /// (as `AgentsHomeView` previously wrapped `.computerCover`).
    func testQuickRowScrollsHorizontallyOnlyEvenUnderRefreshableCover() {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN_MOUSE": "touch", "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_SCREEN_FULL": "1", "ALMA_DEV_SCREEN_WINDOWS": "desktop",
            "ALMA_DEV_SCREEN_PAGED": "1", "ALMA_DEV_SCREEN_REFRESHABLE": "1",
        ]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-screen.keysShown", "NO",
                                "-screen.fitPhone", "NO", "-screen.touchHintSeen", "YES", "-screen.mouseHintSeen", "YES"]
        app.launch()

        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        let railKb = app.buttons["screen.rail.keyboard"].firstMatch
        let cornerKb = app.buttons["screen.keyboardButton"].firstMatch
        if railKb.waitForExistence(timeout: 3) {
            railKb.tap()
        } else {
            XCTAssertTrue(cornerKb.waitForExistence(timeout: 6), "no keyboard button")
            cornerKb.tap()
        }
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 10), "keyboard button brought no keyboard")

        let back = app.buttons["Back"].firstMatch
        XCTAssertTrue(back.waitForExistence(timeout: 6), "no Back button inside quick row")
        let probe = app.staticTexts["screen.debugQuickScroll"].firstMatch
        XCTAssertTrue(probe.waitForExistence(timeout: 6), "no quick-scroll probe")
        sleep(1)

        let start = back.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        // Vertical down, vertical up, and diagonal drags must never move y.
        start.press(forDuration: 0.05, thenDragTo: start.withOffset(CGVector(dx: 0, dy: 120)), withVelocity: .slow, thenHoldForDuration: 0.1)
        start.press(forDuration: 0.05, thenDragTo: start.withOffset(CGVector(dx: 0, dy: -120)), withVelocity: .slow, thenHoldForDuration: 0.1)
        start.press(forDuration: 0.05, thenDragTo: start.withOffset(CGVector(dx: -80, dy: 120)), withVelocity: .slow, thenHoldForDuration: 0.1)
        // Sideways drag must still scroll the strip horizontally.
        start.press(forDuration: 0.05, thenDragTo: start.withOffset(CGVector(dx: -120, dy: 0)), withVelocity: .slow, thenHoldForDuration: 0.1)
        usleep(300_000)

        let report = probe.label
        XCTAssertTrue(report.contains("rc=0"), "refreshControl leaked onto quick row: \(report)")
        XCTAssertTrue(report.contains("abV=0"), "alwaysBounceVertical enabled on quick row: \(report)")
        let parts = report.split(separator: " ")
        let yBounds = parts.first(where: { $0.hasPrefix("y=") })
            .map { $0.dropFirst(2).components(separatedBy: "..").compactMap(Double.init) } ?? []
        XCTAssertEqual(yBounds.count, 2, "missing y range in \(report)")
        if yBounds.count == 2 {
            XCTAssertEqual(yBounds[0], 0, accuracy: 0.5, "quick row scrolled downward: \(report)")
            XCTAssertEqual(yBounds[1], 0, accuracy: 0.5, "quick row scrolled upward: \(report)")
        }
        let xValue = parts.first(where: { $0.hasPrefix("x=") }).flatMap { Double($0.dropFirst(2)) } ?? 0
        XCTAssertGreaterThan(xValue, 20, "quick row failed to scroll horizontally: \(report)")
        shot("row-horizontal-only")
    }
}
