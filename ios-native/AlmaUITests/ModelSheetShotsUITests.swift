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
}
