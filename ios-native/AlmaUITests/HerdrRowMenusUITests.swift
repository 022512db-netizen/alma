import XCTest

/// herdr's rows build their swipe buttons and long-press menu only when
/// they are shown (PM-376: built with every row, they made switching to
/// herdr's list stall). Each still opens with its buttons.
@MainActor
final class HerdrRowMenusUITests: XCTestCase {
    func testSwipesAndMenuStillOpen() {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN": "herdr"]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()

        let row = app.cells.element(boundBy: 2)
        XCTAssertTrue(row.waitForExistence(timeout: 30), "no herdr rows:\n\(app.debugDescription)")
        sleep(1)

        row.press(forDuration: 1.2)
        XCTAssertTrue(app.buttons["Rename"].firstMatch.waitForExistence(timeout: 5), "no long-press menu:\n\(app.debugDescription)")
        save(app, "herdr-row-0-menu")
        app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.95)).tap()
        sleep(1)

        row.swipeLeft()
        XCTAssertTrue(app.buttons["Close"].firstMatch.waitForExistence(timeout: 5), "no trailing swipe buttons:\n\(app.debugDescription)")
        save(app, "herdr-row-1-trailing")
        row.swipeRight()
        sleep(1)

        row.swipeRight()
        let leading = app.buttons["Later"].firstMatch.waitForExistence(timeout: 5) || app.buttons["Handled"].firstMatch.exists
            || app.buttons["Back to List"].firstMatch.exists
        XCTAssertTrue(leading, "no leading swipe buttons:\n\(app.debugDescription)")
        save(app, "herdr-row-2-leading")
        row.swipeLeft()
        sleep(1)

        // The agents in New Tab keep their marks (cached images now).
        let newTab = app.buttons["New Tab"].firstMatch
        XCTAssertTrue(newTab.waitForExistence(timeout: 5), "no New Tab:\n\(app.debugDescription)")
        newTab.tap()
        XCTAssertTrue(app.buttons["Terminal"].firstMatch.waitForExistence(timeout: 5) || app.buttons["Claude"].firstMatch.exists,
                      "New Tab did not open:\n\(app.debugDescription)")
        save(app, "herdr-row-3-newtab")
    }

    private func save(_ app: XCUIApplication, _ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }
}
