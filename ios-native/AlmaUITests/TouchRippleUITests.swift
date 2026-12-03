import XCTest

/// A finger sliding over the chat leaves a wake in its text (TouchRipple):
/// slow drags up and down the design chat, which still scrolls as before.
/// Film it with `simctl io recordVideo` around the run to see the wake.
@MainActor
final class TouchRippleUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func launch(_ env: [String: String] = [:]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_DESIGN_IDLE": "1", "ALMA_DEV_DESIGN_LONG": "6"].merging(env) { $1 }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        return app
    }

    /// A finger sliding across a still page every 2s (ALMA_DEV_TOUCH_RIPPLE),
    /// for the film: nothing scrolls, so every moving pixel is the wake.
    func testWakeOnAStillPage() throws {
        let app = launch(["ALMA_DEV_TOUCH_RIPPLE": "2"])
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 20), "no chat")
        sleep(7)
        XCTAssertEqual(app.state, .runningForeground)
    }

    /// A fingertip touching the middle of a still page every 1.6s and
    /// lifting after a short hold (ALMA_DEV_TOUCH_TAP), for the film: rings
    /// as a touch leaves on a pond, and softer ones as it comes out.
    func testTapsOnAStillPage() throws {
        let app = launch(["ALMA_DEV_TOUCH_TAP": "1.6", "ALMA_DEV_TOUCH_HOLD": "0.3"])
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 20), "no chat")
        sleep(6)
        // Real taps and a hold too: the app keeps answering under them.
        let window = app.windows.firstMatch
        window.coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.5)).tap()
        sleep(1)
        window.coordinate(withNormalizedOffset: CGVector(dx: 0.7, dy: 0.35)).press(forDuration: 0.4)
        sleep(2)
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        XCTAssertEqual(app.state, .runningForeground)
    }

    func testSwipesScrollAndLeaveTheAppAnswering() throws {
        let app = launch()
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 20), "no chat")
        sleep(2)

        let window = app.windows.firstMatch
        func point(_ x: CGFloat, _ y: CGFloat) -> XCUICoordinate {
            window.coordinate(withNormalizedOffset: CGVector(dx: x, dy: y))
        }
        let before = XCUIScreen.main.screenshot().pngRepresentation
        // Down toward older messages, slowly, then a quicker diagonal back.
        point(0.45, 0.3).press(forDuration: 0.05, thenDragTo: point(0.55, 0.7), withVelocity: .slow, thenHoldForDuration: 0.6)
        sleep(1)
        point(0.3, 0.75).press(forDuration: 0.05, thenDragTo: point(0.7, 0.35), withVelocity: .default, thenHoldForDuration: 0.6)
        sleep(1)
        point(0.5, 0.25).press(forDuration: 0.05, thenDragTo: point(0.5, 0.6), withVelocity: .slow, thenHoldForDuration: 0.6)
        sleep(2)
        let after = XCUIScreen.main.screenshot().pngRepresentation
        XCTAssertNotEqual(before, after, "the chat did not scroll under the finger")
        // A hung main thread fails here: XCUITest cannot snapshot it.
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        XCTAssertEqual(app.state, .runningForeground)
    }
}
