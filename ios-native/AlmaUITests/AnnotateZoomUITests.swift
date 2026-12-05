import XCTest

/// Annotate & Edit zooms: two fingers pinch the picture in and move it, one
/// finger still draws on it zoomed, and the pinch itself leaves no mark.
/// Shots go to DESIGN_SHOTS_DIR (pass it as TEST_RUNNER_DESIGN_SHOTS_DIR).
final class AnnotateZoomUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testPinchZoomsAndOneFingerStillDraws() throws {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "annotate", "ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launch()
        XCTAssertTrue(app.staticTexts["Draw on the spots to change"].waitForExistence(timeout: 30))
        sleep(1)
        shot("1-fitted")

        let window = app.otherElements["annotate.surface"].firstMatch
        XCTAssertTrue(window.waitForExistence(timeout: 5), "no drawing surface")
        window.pinch(withScale: 3, velocity: 2)
        sleep(1)
        shot("2-zoomed")
        // A pinch is not a stroke: no mark, so the hint is still there.
        XCTAssertTrue(app.staticTexts["Draw on the spots to change"].exists, "the pinch drew a mark")
        XCTAssertFalse(app.staticTexts["Add a note"].exists, "the pinch drew a mark")

        // Fingers together again: back to the fitted size.
        window.pinch(withScale: 0.3, velocity: -1)
        sleep(1)
        shot("2b-pinched-out")
        window.pinch(withScale: 3, velocity: 2)
        sleep(1)
        shot("2c-zoomed-again")

        let from = window.coordinate(withNormalizedOffset: CGVector(dx: 0.35, dy: 0.45))
        let to = window.coordinate(withNormalizedOffset: CGVector(dx: 0.65, dy: 0.55))
        from.press(forDuration: 0.05, thenDragTo: to)
        sleep(1)
        shot("3-drawn-zoomed")
        XCTAssertTrue(app.staticTexts["Add a note"].firstMatch.waitForExistence(timeout: 3), "one finger no longer draws when zoomed")
        app.buttons["Done"].firstMatch.tap()
        sleep(1)

        window.pinch(withScale: 0.2, velocity: -2)
        sleep(1)
        shot("4-back-to-fit")
        XCTAssertEqual(app.state, .runningForeground)
    }
}
