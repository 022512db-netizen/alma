import XCTest

/// Quote and Add as Reference from an agent's Files (ALMA_DEV_SCREEN=herdr):
/// a passage of NOTES.md picked in its preview lands in the pane's own
/// composer, a quote over it or a `path:line` tile beside it, and goes to
/// the agent with the message. What the agent was sent is read back from
/// ALMA_DEV_HERDR_PROMPT_LOG. PNGs go to DESIGN_SHOTS_DIR.
final class HerdrFileQuoteUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }
    /// A host path: the app and this runner are both on the Mac's file system.
    private let log = "/tmp/alma-herdr-file-quote-\(ProcessInfo.processInfo.processIdentifier).jsonl"

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    private func prompts() -> [String] {
        guard let s = try? String(contentsOfFile: log, encoding: .utf8) else { return [] }
        return s.split(separator: "\n").compactMap { try? JSONDecoder().decode(String.self, from: Data($0.utf8)) }
    }

    private func open(select: String) -> XCUIApplication {
        let app = XCUIApplication()
        // The labels this test finds are the English ones.
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p3",
                                 "ALMA_DEV_HERDR_PROMPT_LOG": log, "ALMA_DEV_FILE_QUOTE_SELECT": select]
        app.launch()
        return app
    }

    /// Files → NOTES.md → the quote sheet, with `select` held.
    private func pick(_ app: XCUIApplication, _ name: String) {
        // p3's chat is up first (DevHerdrFixture.chat).
        if !app.staticTexts["Raise the deployment target to iOS 17."].firstMatch.waitForExistence(timeout: 30) {
            shot("herdr-file-quote-\(name)-no-chat")
            print(app.debugDescription)
        }
        sleep(2)
        let more = app.buttons["More"].firstMatch
        // In a phone's More the item reads "Browse Files" over the folder.
        let browse = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Browse Files")).firstMatch
        if !browse.exists {
            if !more.waitForExistence(timeout: 10) {
                shot("herdr-file-quote-\(name)-no-more")
                print(app.debugDescription)
            }
            XCTAssertTrue(more.exists, "the pane's More menu")
            more.tap()
            if !browse.waitForExistence(timeout: 5) {
                shot("herdr-file-quote-\(name)-no-browse")
                print(app.debugDescription)
            }
        }
        XCTAssertTrue(browse.exists, "Browse Files")
        browse.tap()
        let file = app.staticTexts["NOTES.md"].firstMatch
        XCTAssertTrue(file.waitForExistence(timeout: 15), "NOTES.md in the pane's folder")
        file.tap()
        let quote = app.buttons["fileQuote.open"].firstMatch
        XCTAssertTrue(quote.waitForExistence(timeout: 15), "the preview offers Quote selection in an agent's Files")
        sleep(1)
        shot("herdr-file-quote-\(name)-0-preview")
        quote.tap()
        XCTAssertTrue(app.textViews["fileQuote.text"].waitForExistence(timeout: 10))
        sleep(2)
    }

    func testQuoteAndReference() throws {
        try? FileManager.default.removeItem(atPath: log)

        // Quote: over the composer, the caret in it; the agent gets the
        // passage as a blockquote with where it is from.
        var app = open(select: "Run the hard labor skill before shipping a build.")
        pick(app, "quote")
        let q = app.buttons["fileQuote.quote"].firstMatch
        XCTAssertTrue(q.waitForExistence(timeout: 10), "a held passage offers Quote")
        XCTAssertTrue(app.buttons["fileQuote.reference"].exists, "and Add as Reference")
        shot("herdr-file-quote-1-selected")
        q.tap()
        let cancel = app.buttons["cancelReply"].firstMatch
        XCTAssertTrue(cancel.waitForExistence(timeout: 10), "the quote waits over the pane's composer")
        XCTAssertFalse(app.textViews["fileQuote.text"].exists, "the sheets went away")
        sleep(1)
        shot("herdr-file-quote-2-composer")
        app.typeText("Why before shipping?")
        sleep(1)
        app.buttons["Send"].firstMatch.tap()
        let want = "> Run the hard labor skill before shipping a build.\n>\n> — NOTES.md:3\n\nWhy before shipping?"
        let sent = expectation(for: NSPredicate { _, _ in self.prompts().last == want }, evaluatedWith: nil)
        wait(for: [sent], timeout: 15)
        XCTAssertEqual(prompts().last, want)
        sleep(2)
        shot("herdr-file-quote-3-sent")
        app.terminate()

        // Add as Reference: NOTES.md:5 as a tile, sent in front.
        app = open(select: "Keep the changelog short.")
        pick(app, "reference")
        let r = app.buttons["fileQuote.reference"].firstMatch
        XCTAssertTrue(r.waitForExistence(timeout: 10))
        shot("herdr-file-quote-4-selected")
        r.tap()
        XCTAssertTrue(app.staticTexts["NOTES.md L5"].firstMatch.waitForExistence(timeout: 10), "the reference tile in the composer")
        XCTAssertTrue(app.staticTexts["Added to the message as a reference"].firstMatch.exists, "feedback for Add as Reference")
        sleep(1)
        shot("herdr-file-quote-5-reference")
        app.typeText("Tighten this.")
        sleep(1)
        app.buttons["Send"].firstMatch.tap()
        let sentRef = expectation(for: NSPredicate { _, _ in self.prompts().last == "NOTES.md:5 Tighten this." }, evaluatedWith: nil)
        wait(for: [sentRef], timeout: 15)
        sleep(2)
        shot("herdr-file-quote-6-reference-sent")
    }

    /// Add to Chat on a file's menu in an agent's Files: `@path` goes into
    /// the pane's composer and to the agent with the message, as the
    /// desktop's Mention in chat does.
    func testAddToChat() throws {
        try? FileManager.default.removeItem(atPath: log)
        let app = open(select: "")
        if !app.staticTexts["Raise the deployment target to iOS 17."].firstMatch.waitForExistence(timeout: 30) {
            shot("herdr-add-to-chat-no-chat")
        }
        sleep(2)
        let browse = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Browse Files")).firstMatch
        if !browse.exists {
            let more = app.buttons["More"].firstMatch
            XCTAssertTrue(more.waitForExistence(timeout: 10), "the pane's More menu")
            more.tap()
            XCTAssertTrue(browse.waitForExistence(timeout: 5), "Browse Files")
        }
        browse.tap()
        let file = app.staticTexts["NOTES.md"].firstMatch
        XCTAssertTrue(file.waitForExistence(timeout: 15), "NOTES.md in the pane's folder")
        sleep(1)
        file.press(forDuration: 1.2)
        let add = app.buttons["Add to Chat"].firstMatch
        if !add.waitForExistence(timeout: 5) {
            shot("herdr-add-to-chat-no-item")
            print(app.debugDescription)
        }
        XCTAssertTrue(add.exists, "Add to Chat on the file's menu")
        shot("herdr-add-to-chat-1-menu")
        add.tap()
        XCTAssertTrue(app.buttons["Send"].firstMatch.waitForExistence(timeout: 10), "back at the pane's composer")
        sleep(1)
        shot("herdr-add-to-chat-2-composer")
        app.typeText("Summarize it.")
        sleep(1)
        app.buttons["Send"].firstMatch.tap()
        let sent = expectation(for: NSPredicate { _, _ in
            guard let p = self.prompts().last else { return false }
            return p.hasPrefix("@") && p.hasSuffix("NOTES.md Summarize it.")
        }, evaluatedWith: nil)
        wait(for: [sent], timeout: 15)
        print("SENT:", prompts().last ?? "")
        sleep(2)
        shot("herdr-add-to-chat-3-sent")
    }
}
