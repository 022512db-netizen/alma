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

    /// Sideways with the keys shown, the full page's picture fills the
    /// screen: no band of black above it, edge to edge one way, the bars
    /// floating over it (an iPhone Duo showed 70pt of black on top and
    /// the picture's bottom under opaque keys).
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
        XCTAssertEqual(f.minY, side.minY, accuracy: 1, "a band above the picture: \(f) in \(side)")
        XCTAssertTrue(abs(f.height - side.height) < 1 || abs(f.width - side.width) < 1,
                      "the picture fills neither way: \(f) in \(side)")
        XCTAssertTrue(app.buttons["Show Keyboard"].firstMatch.exists, "no keyboard bar")
    }

    func testTabKeyboardSideways() { run([:]) }
    func testFullPageKeyboardSideways() { run(["ALMA_DEV_SCREEN_FULL": "1"]) }
    /// The same over live video (the Metal surface), as a real link draws it.
    func testTabKeyboardSidewaysVideo() { run(["ALMA_DEV_SCREEN_VIDEO": "live"]) }
    func testFullPageKeyboardSidewaysVideo() { run(["ALMA_DEV_SCREEN_FULL": "1", "ALMA_DEV_SCREEN_VIDEO": "live"]) }
}
