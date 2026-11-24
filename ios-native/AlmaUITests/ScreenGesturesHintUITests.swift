import XCTest

/// The remote screen's gestures in touch: shown the first time, and again
/// from a long press on the mode button (Discord: jym could not find how
/// to drag a window).
@MainActor
final class ScreenGesturesHintUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot() {
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.lifetime = .keepAlways
        add(a)
    }

    func testTouchGesturesShowFirstAndOnLongPress() {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_FULL": "1",
            "ALMA_DEV_SCREEN_WINDOWS": "window", "ALMA_DEV_SCREEN_VIDEO": "live",
        ]
        // Never seen, touch: the argument domain wins over what earlier runs saved.
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                "-screen.touchHintSeen", "NO", "-screen.mouseMode", "NO"]
        app.launch()
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        let row = app.staticTexts["Tap, then touch again and slide"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 10), "no touch gestures the first time")
        shot()
        app.buttons["Dismiss"].firstMatch.tap()
        XCTAssertTrue(row.waitForNonExistence(timeout: 5), "the card did not go")

        let full = app.buttons["Full screen"].firstMatch
        if !app.buttons["Turn sideways"].firstMatch.exists, full.exists { full.tap(); sleep(2) }
        app.buttons["Mouse mode"].firstMatch.press(forDuration: 1.2)
        let gestures = app.buttons["Gestures"].firstMatch
        XCTAssertTrue(gestures.waitForExistence(timeout: 5), "no Gestures in the mode button's menu")
        gestures.tap()
        XCTAssertTrue(row.waitForExistence(timeout: 5), "Gestures did not bring the card back")
        shot()
    }
}
