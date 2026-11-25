import XCTest

/// Archived chats against a stand-in Mac that keeps three
/// (ALMA_DEV_SCREEN=herdr; FakeHerdrBackend answers /api/herdr/archive):
/// the list ends in an Archived row, its page lists them, and Reopen takes
/// one off it. Shots go to DESIGN_SHOTS_DIR when it is set.
final class HerdrArchiveUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testArchivedRowListAndReopen() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.staticTexts["Fix the iOS archive"].firstMatch.waitForExistence(timeout: 30))
        sleep(2)

        // The row sits at the bottom of the list.
        let row = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Archived'")).firstMatch
        for _ in 0..<6 where !(row.exists && row.isHittable) {
            app.swipeUp()
        }
        let shown = row.waitForExistence(timeout: 5)
        shot("archive-row")
        if !shown { print(app.debugDescription) }
        XCTAssertTrue(shown, "no Archived row at the bottom of the list")
        XCTAssertTrue(row.label.contains("3"), "the Archived row doesn't count 3: \(row.label)")
        row.tap()

        let first = app.staticTexts["Tighten the sidebar row spacing"].firstMatch
        XCTAssertTrue(first.waitForExistence(timeout: 10), "the archived page doesn't list the chat")
        XCTAssertTrue(app.staticTexts["Chart the relay's reconnects"].firstMatch.exists)
        XCTAssertTrue(app.switches["Archive idle chats automatically"].firstMatch.exists)
        sleep(1)
        shot("archive-list")

        first.tap()
        let gone = expectation(for: NSPredicate(format: "exists == false"), evaluatedWith: first)
        wait(for: [gone], timeout: 10)
        XCTAssertTrue(app.staticTexts["Chart the relay's reconnects"].firstMatch.exists, "Reopen took the other chats too")
        shot("archive-reopened")
    }
}
