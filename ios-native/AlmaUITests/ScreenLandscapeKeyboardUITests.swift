import XCTest

/// An iPhone turned sideways on the Computer screen: the keyboard button
/// in the middle of the bottom bar opens the keyboard and closes it again
/// without the app going down, and the screen comes back when the phone is
/// turned upright (Discord: jym).
@MainActor
final class ScreenLandscapeKeyboardUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    private func run(_ env: [String: String]) {
        let app = XCUIApplication()
        app.launchEnvironment = env.merging([
            "ALMA_DEV_SCREEN_MOUSE": "touch", "ALMA_DEV_NO_SAFE_MODE": "1",
        ]) { a, _ in a }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        sleep(2)
        XCUIDevice.shared.orientation = .landscapeLeft
        sleep(2)
        // Sideways, the full page hides its keys: the top bar's keyboard
        // button brings them back.
        let keys = app.buttons["Show keys"].firstMatch
        if keys.waitForExistence(timeout: 3) {
            keys.tap()
            sleep(2)
            XCTAssertEqual(app.state, .runningForeground, "the app went down showing the keys sideways")
            add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        }
        for round in 0..<3 {
            let show = app.buttons["Show Keyboard"].firstMatch
            XCTAssertTrue(show.waitForExistence(timeout: 10), "no keyboard button (round \(round))")
            show.tap()
            sleep(2)
            XCTAssertEqual(app.state, .runningForeground, "the app went down opening the keyboard sideways")
            add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
            let hide = app.buttons["Hide Keyboard"].firstMatch
            if hide.waitForExistence(timeout: 5) { hide.tap() }
            sleep(1)
            XCTAssertEqual(app.state, .runningForeground, "the app went down closing the keyboard sideways")
        }
        app.buttons["Show Keyboard"].firstMatch.tap()
        sleep(1)
        XCUIDevice.shared.orientation = .portrait
        sleep(2)
        XCTAssertEqual(app.state, .runningForeground, "the app went down turning upright")
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 10))
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
    }

    /// Sideways with the keys shown, the full page's picture fills what the
    /// bars leave, from the top bar's bottom edge to the keys bar's top:
    /// edge to edge one way, the black even the other (an iPhone Duo showed
    /// 70pt of black on top and the picture's bottom under opaque keys, and
    /// later a picture that "only moved up", 2026-11-29 21:46).
    func testFullPageFillsSideways() {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN_MOUSE": "touch", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_FULL": "1",
        ]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        let stage = app.otherElements["screen.stage"].firstMatch
        XCTAssertTrue(stage.waitForExistence(timeout: 30), "no stage")
        sleep(2)
        let window = app.windows.firstMatch.frame
        let upright = stage.frame
        XCTAssertEqual(upright.width, window.width, accuracy: 1, "upright, the picture is not edge to edge: \(upright) in \(window)")
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        XCUIDevice.shared.orientation = .landscapeLeft
        sleep(2)
        let keys = app.buttons["Show keys"].firstMatch
        XCTAssertTrue(keys.waitForExistence(timeout: 5), "no keys button sideways")
        keys.tap()
        sleep(2)
        let side = app.windows.firstMatch.frame
        let f = stage.frame
        let shot = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        shot.lifetime = .keepAlways
        add(shot)
        // The top bar has the band at the top, the picture everything
        // below it: right under the bar, never under it (the bar over the
        // Mac's menu bar, 2026-11-29 21:45).
        let bar = app.otherElements["screen.topBar"].firstMatch.frame
        XCTAssertGreaterThanOrEqual(f.minY, bar.maxY - 0.5, "the picture \(f) under the top bar \(bar) in \(side)")
        guard let room = ScreenFill.room(app, around: f) else { XCTFail("no room around \(f)"); return }
        print("landscape keys: window \(ScreenFill.text(side)) top bar \(ScreenFill.text(bar)) \(ScreenFill.describe(f, in: room))")
        // Under the capsule and its band's 6-point bottom margin.
        XCTAssertEqual(room.minY, bar.maxY + 6, accuracy: 1, "the room \(room) not right under the top bar \(bar)")
        let keysBar = app.otherElements["screen.keysBar"].firstMatch.frame
        XCTAssertEqual(room.maxY, keysBar.minY, accuracy: 1, "the room \(room) not down to the keys bar \(keysBar)")
        ScreenFill.check(f, in: room, "sideways")
        XCTAssertTrue(app.buttons["Show Keyboard"].firstMatch.exists, "no keyboard bar")
    }

    func testTabKeyboardSideways() { run([:]) }
    func testFullPageKeyboardSideways() { run(["ALMA_DEV_SCREEN_FULL": "1"]) }
    /// The same over live video (the Metal surface), as a real link draws it.
    func testTabKeyboardSidewaysVideo() { run(["ALMA_DEV_SCREEN_VIDEO": "live"]) }
    func testFullPageKeyboardSidewaysVideo() { run(["ALMA_DEV_SCREEN_FULL": "1", "ALMA_DEV_SCREEN_VIDEO": "live"]) }
}
