import XCTest

/// The model sheet (the model in use highlighted, its thinking level beside
/// it) and the thinking-level page, written to DESIGN_SHOTS_DIR.
final class ModelSheetShotsUITests: XCTestCase {
    private func save(_ name: String) {
        let env = ProcessInfo.processInfo.environment
        guard let dir = env["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(env["DESIGN_SHOTS_SUFFIX"] ?? "").png"))
    }

    func testModelSheet() throws {
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "models", "ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.buttons["Claude Opus 5.5"].waitForExistence(timeout: 20))
        sleep(1)
        save("models-1-sheet")

        let effort = app.buttons["modelEffort"]
        XCTAssertTrue(effort.exists)
        XCTAssertEqual(effort.value as? String, "Medium")
        effort.tap()
        let slider = app.descendants(matching: .any)["effortSlider"]
        XCTAssertTrue(slider.waitForExistence(timeout: 5))
        sleep(1)
        save("models-2-effort")
        // A tap near the end lands on the last stop.
        slider.coordinate(withNormalizedOffset: CGVector(dx: 0.95, dy: 0.5)).tap()
        usleep(500_000)
        XCTAssertEqual(slider.value as? String, "Max")
        save("models-3-effort-max")
        app.navigationBars.buttons.firstMatch.tap()
        XCTAssertTrue(effort.waitForExistence(timeout: 5))
        XCTAssertEqual(effort.value as? String, "Max")
    }

    /// Been (iOS, 12-03): at the half-height stop, a swipe up on the list
    /// only tugged the sheet and sprang back. It must either grow the sheet
    /// to full height or scroll the list.
    func testMediumDetentSwipeUp() throws {
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "models", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_MODELS_MANY": "1"]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        let row = app.buttons["Claude Haiku 5.5"]
        XCTAssertTrue(row.waitForExistence(timeout: 20))
        sleep(2)
        let bar = app.navigationBars.firstMatch
        let y0 = bar.frame.minY
        save("models-swipe-0")
        let s = row.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        s.press(forDuration: 0.05, thenDragTo: s.withOffset(CGVector(dx: 0, dy: -220)), withVelocity: .slow, thenHoldForDuration: 0.05)
        sleep(2)
        let y1 = bar.frame.minY
        save("models-swipe-1")
        let first = app.buttons["Claude Opus 5.5"]
        let scrolled = !first.isHittable
        print("DETENT y0=\(y0) y1=\(y1) scrolled=\(scrolled)")
        XCTAssertTrue(y1 < y0 - 100 || scrolled, "sheet stayed at half height and the list did not scroll (y0 \(y0), y1 \(y1))")
    }

    /// The same with a quick flick, the way a thumb does it on a phone.
    func testMediumDetentFlick() throws {
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "models", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_MODELS_MANY": "1"]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        let row = app.buttons["Claude Haiku 5.5"]
        XCTAssertTrue(row.waitForExistence(timeout: 20))
        sleep(2)
        let bar = app.navigationBars.firstMatch
        let y0 = bar.frame.minY
        // A thumb's flick: a quick drag, let go while still moving. (A
        // synthesized drag ends at rest, so the sheet settles by where it
        // was let go: it has to pass the halfway point.)
        let s = row.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        s.press(forDuration: 0.02, thenDragTo: s.withOffset(CGVector(dx: 0, dy: -200)), withVelocity: .fast, thenHoldForDuration: 0)
        sleep(2)
        let y1 = bar.frame.minY
        save("models-flick-1")
        let first = app.buttons["Claude Opus 5.5"]
        let scrolled = !first.isHittable
        print("FLICK y0=\(y0) y1=\(y1) scrolled=\(scrolled)")
        XCTAssertTrue(y1 < y0 - 100, "a flick at half height left the sheet there (y0 \(y0), y1 \(y1), list scrolled \(scrolled))")
    }
}
