import XCTest

/// In touch mode a tap on the computer's picture leaves a ring where it
/// landed: with no pointer drawn, nothing else showed which spot the Mac was
/// told to click. The ring is held for the photo; normally it fades in a third
/// of a second. PNGs go to DESIGN_SHOTS_DIR.
@MainActor
final class ScreenTapMarkUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    func testTouchTapLeavesMark() throws {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN_MOUSE": "touch", "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_SCREEN_FULL": "1", "ALMA_DEV_SCREEN_WINDOWS": "window",
            "ALMA_DEV_SCREEN_VIDEO": "live", "ALMA_DEV_SCREEN_TAPMARK_LIFE": "30",
        ]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                "-screen.touchHintSeen", "YES", "-screen.mouseHintSeen", "YES"]
        app.launch()
        let stage = app.otherElements["screen.stage"].firstMatch
        XCTAssertTrue(stage.waitForExistence(timeout: 30), "no stage")
        sleep(2)
        stage.coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.4)).tap()
        sleep(1)
        stage.coordinate(withNormalizedOffset: CGVector(dx: 0.7, dy: 0.6)).press(forDuration: 1.0)
        sleep(1)
        XCTAssertEqual(app.state, .runningForeground)
        let shot = XCUIScreen.main.screenshot()
        let a = XCTAttachment(screenshot: shot)
        a.lifetime = .keepAlways
        add(a)
        if let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? shot.pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("screen-tap-mark.png"))
        }
    }
}
