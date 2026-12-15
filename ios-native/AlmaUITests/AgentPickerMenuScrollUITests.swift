import XCTest

/// The brain menu by + keeps its place while the agent works: scrolled to
/// its last row with the keyboard up (so the menu is short and scrolls),
/// it stays there while the pane keeps printing. It used to jump back to
/// its top on every redraw of the composer.
@MainActor
final class AgentPickerMenuScrollUITests: XCTestCase {
    func testMenuStaysScrolledWhileTheAgentPrints() {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_SCREEN": "herdr",
            "ALMA_DEV_HERDR_OPEN": "p3",
            "ALMA_DEV_HERDR_PICKER_TICK": "1",
        ]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()

        let input = app.textViews.firstMatch
        XCTAssertTrue(input.waitForExistence(timeout: 30), "no agent composer")
        input.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5), "no keyboard")

        let brain = app.buttons["agentPicker"].firstMatch
        XCTAssertTrue(brain.waitForExistence(timeout: 10), "no brain by +")
        brain.tap()
        sleep(1)
        save(app, "picker-scroll-0-open")
        // Its top row says it is open; with the keyboard up its last rows
        // are only made once scrolled to.
        let top = app.buttons["Opus"].firstMatch
        XCTAssertTrue(top.waitForExistence(timeout: 5), "menu did not open:\n\(app.debugDescription)")
        let compact = app.buttons["Compact context"].firstMatch
        // Swiped where the top row was: it scrolls away, the place stays in the menu.
        let from = top.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).withOffset(CGVector(dx: 0, dy: 160))
        let to = from.withOffset(CGVector(dx: 0, dy: -150))
        for _ in 0..<6 where !(compact.exists && compact.isHittable) {
            from.press(forDuration: 0.01, thenDragTo: to, withVelocity: .fast, thenHoldForDuration: 0)
            sleep(1)
        }
        XCTAssertTrue(compact.exists && compact.isHittable, "could not scroll the menu to its end:\n\(app.debugDescription)")
        let settled = compact.frame
        save(app, "picker-scroll-1-end")

        // The pane keeps printing; the menu must not go back to its top.
        for i in 0..<6 {
            sleep(1)
            XCTAssertTrue(compact.exists, "the menu closed")
            XCTAssertEqual(compact.frame.minY, settled.minY, accuracy: 2, "the menu scrolled on its own after \(i + 1)s")
        }
        save(app, "picker-scroll-2-after")
    }

    private func save(_ app: XCUIApplication, _ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }
}
