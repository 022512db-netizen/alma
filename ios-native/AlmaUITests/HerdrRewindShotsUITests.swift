import XCTest

/// Rewind in an agent's chat (ALMA_DEV_SCREEN=herdr, p3's finished chat
/// with ALMA_DEV_HERDR_CITE=1; the stand-in Mac answers rewind): Rewind to
/// here on a message's menu, the ways back with what the code would lose,
/// the message back in the composer; then /rewind's list of messages.
/// PNGs go to DESIGN_SHOTS_DIR (pass it as TEST_RUNNER_DESIGN_SHOTS_DIR);
/// DESIGN_SHOTS_APPEARANCE=dark|light picks the theme.
final class HerdrRewindShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private var env: [String: String] { ProcessInfo.processInfo.environment }
    private var appearance: String { env["DESIGN_SHOTS_APPEARANCE"] ?? "light" }

    private func shot(_ name: String) {
        guard let dir = env["DESIGN_SHOTS_DIR"] else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)-\(appearance).png"))
    }

    private func open() -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p3",
                                 "ALMA_DEV_HERDR_CITE": "1", "ALMA_DEV_APPEARANCE": appearance]
        app.launch()
        return app
    }

    func testRewindFromAMessage() throws {
        let app = open()
        // The second message: the code has a snapshot from then.
        let bubble = app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'iOS 15 build catch this'")).firstMatch
        XCTAssertTrue(bubble.waitForExistence(timeout: 30), "p3's second message")
        sleep(1)
        bubble.press(forDuration: 1.2)
        let item = app.buttons["Rewind to here"]
        XCTAssertTrue(item.waitForExistence(timeout: 10), "a sent message's menu has Rewind to here")
        sleep(1)
        shot("rewind-1-menu")

        item.tap()
        XCTAssertTrue(app.buttons["Restore code and conversation"].waitForExistence(timeout: 10), "the ways back")
        XCTAssertTrue(app.buttons["Restore conversation"].exists)
        XCTAssertTrue(app.buttons["Restore code"].exists)
        let line = app.staticTexts.containing(NSPredicate(format: "label BEGINSWITH '7 files go back'")).firstMatch
        XCTAssertTrue(line.waitForExistence(timeout: 10), "what putting the code back changes")
        sleep(1)
        shot("rewind-2-sheet")

        app.navigationBars.buttons["Rewind"].tap()
        let notice = app.staticTexts["Rewound the conversation and the code. Your message is back in the box."]
        XCTAssertTrue(notice.waitForExistence(timeout: 15), "the rewind is said under the composer")
        let back = app.textViews.firstMatch.value as? String ?? ""
        XCTAssertTrue(back.contains("iOS 15 build catch this"), "the message is back in the composer")
        XCTAssertFalse(back.contains(">"), "its quote goes back over the composer, not into the text")
        XCTAssertTrue(app.buttons["cancelReply"].exists, "the quote waits over the composer, as it was sent")
        sleep(1)
        shot("rewind-3-done")
    }

    func testSlashRewindPicksAMessage() throws {
        let app = open()
        let field = app.textViews.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 30))
        sleep(1)
        field.tap()
        field.typeText("/rew")
        let row = app.staticTexts["Rewind the chat and its code to before a message"]
        XCTAssertTrue(row.waitForExistence(timeout: 10), "/rewind among the slash commands")
        sleep(1)
        shot("rewind-4-slash")

        row.tap()
        // Newest first, a quoting message by what was typed after it.
        let newest = app.staticTexts["Same error on the Mac target?"]
        XCTAssertTrue(newest.waitForExistence(timeout: 10), "the list of messages")
        XCTAssertFalse((field.value as? String ?? "").contains("/rew"), "nothing is sent, the field is cleared")
        sleep(1)
        shot("rewind-5-picker")

        // The row, not the chat's bubble behind the sheet.
        app.buttons.containing(NSPredicate(format: "label CONTAINS 'archive fails on CI'")).firstMatch.tap()
        // The first message is from before any snapshot: its conversation only.
        XCTAssertTrue(app.buttons["Restore conversation"].waitForExistence(timeout: 10))
        XCTAssertFalse(app.buttons["Restore code"].exists)
        sleep(1)
        shot("rewind-6-picked")
    }
}
