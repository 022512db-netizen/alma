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

    /// The steps over the question, as the terminal's row has them: a tap
    /// on one goes there (Left and Right), back to change an answer too.
    func testStepsGoBackAndForth() throws {
        let app = launch("ask")
        let first = app.buttons.matching(NSPredicate(format: "label CONTAINS 'SQLite'")).firstMatch
        XCTAssertTrue(first.waitForExistence(timeout: 30), "the first question isn't shown")
        XCTAssertTrue(app.buttons["promptTab.1"].waitForExistence(timeout: 5), "no steps over the question")
        save("ask-7-steps")
        first.tap()
        XCTAssertTrue(text(app, "Run the tests before each sync?").waitForExistence(timeout: 10), "the banner didn't go on to the second question")
        app.buttons["promptTab.0"].tap()
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label CONTAINS 'SQLite'")).firstMatch.waitForExistence(timeout: 10), "the first step didn't come back")
        save("ask-8-back")
        app.buttons["promptTab.1"].tap()
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label CONTAINS 'Every time'")).firstMatch.waitForExistence(timeout: 10), "the second step didn't come back")
    }

    func testAnsweredOnTheMac() throws {
        let app = launch("ask-mac")
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label CONTAINS 'SQLite'")).firstMatch.waitForExistence(timeout: 30), "the first question isn't shown")
        // Nothing tapped: the Mac's terminal answers it 5s on.
        XCTAssertTrue(text(app, "Run the tests before each sync?").waitForExistence(timeout: 15), "the banner stayed on the first question")
        save("ask-3-mac")
    }

    /// The screen's reads hang (a link dropping): the question shows from
    /// the transcript's call meanwhile, a choice tapped then isn't sent, and
    /// once the screen reads again it goes, by the screen's own row.
    func testScreenStalled() throws {
        let app = launch("ask-stall")
        let first = app.buttons.matching(NSPredicate(format: "label CONTAINS 'SQLite'")).firstMatch
        XCTAssertTrue(first.waitForExistence(timeout: 12), "the question isn't shown while the screen hangs")
        XCTAssertTrue(text(app, "Which database should the sync use?").exists)
        save("ask-4-stalled")
        first.tap()
        XCTAssertTrue(text(app, "Not sent").waitForExistence(timeout: 10), "a choice tapped while the screen hangs didn't say it wasn't sent")
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label CONTAINS 'Postgres'")).firstMatch.exists, "the question didn't come back")
        save("ask-5-not-sent")
        // The reads come through 20s after the first.
        Thread.sleep(forTimeInterval: 16)
        app.buttons.matching(NSPredicate(format: "label CONTAINS 'SQLite'")).firstMatch.tap()
        // (The transcript's card lists both questions: the banner's choices tell.)
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label CONTAINS 'Every time'")).firstMatch.waitForExistence(timeout: 15), "the choice didn't go once the screen read again")
        save("ask-6-second")
    }
}
