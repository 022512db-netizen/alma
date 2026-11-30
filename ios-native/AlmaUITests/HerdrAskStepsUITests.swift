import XCTest

/// An agent's AskUserQuestion of two questions: the banner goes on to the
/// second once the first is answered, here or in the Mac's terminal, with
/// the pane's status unchanged (still waiting on you).
final class HerdrAskStepsUITests: XCTestCase {
    private func launch(_ mode: String) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1", "ALMA_DEV_HERDR_APPROVAL": mode]
        app.launch()
        return app
    }

    private func save(_ name: String) {
        let env = ProcessInfo.processInfo.environment
        guard let dir = env["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func text(_ app: XCUIApplication, _ s: String) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", s)).firstMatch
    }

    func testAnsweredHere() throws {
        let app = launch("ask")
        let first = app.buttons.matching(NSPredicate(format: "label CONTAINS 'SQLite'")).firstMatch
        XCTAssertTrue(first.waitForExistence(timeout: 30), "the first question isn't shown")
        save("ask-1-first")
        first.tap()
        XCTAssertTrue(text(app, "Run the tests before each sync?").waitForExistence(timeout: 10), "the banner didn't go on to the second question")
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label CONTAINS 'Every time'")).firstMatch.exists)
        XCTAssertFalse(app.buttons.matching(NSPredicate(format: "label CONTAINS 'SQLite'")).firstMatch.exists, "the first question stayed")
        save("ask-2-second")
    }

    func testAnsweredOnTheMac() throws {
        let app = launch("ask-mac")
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label CONTAINS 'SQLite'")).firstMatch.waitForExistence(timeout: 30), "the first question isn't shown")
        // Nothing tapped: the Mac's terminal answers it 5s on.
        XCTAssertTrue(text(app, "Run the tests before each sync?").waitForExistence(timeout: 15), "the banner stayed on the first question")
        save("ask-3-mac")
    }
}
