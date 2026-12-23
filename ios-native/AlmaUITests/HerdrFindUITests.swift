import XCTest

/// Find in an agent's chat (ALMA_DEV_SCREEN=herdr, p3's quoting chat):
/// Find (under More on a phone) puts the bar in the composer's place, counts the
/// matches in what was said and answered, starts at the latest, and the
/// chevrons step through them; Done brings the composer back. PNGs go to
/// DESIGN_SHOTS_DIR (pass it as TEST_RUNNER_DESIGN_SHOTS_DIR).
final class HerdrFindUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testFindInAgentChat() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p3", "ALMA_DEV_HERDR_CITE": "1"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.descendants(matching: .any).matching(identifier: "citeCard").firstMatch.waitForExistence(timeout: 30), "the chat loads")
        sleep(1)

        // A phone's header keeps More alone; Find, the view switch and the
        // apps wait under it, so the title keeps its room.
        // Not the composer's own More.
        let more = app.navigationBars.buttons["More"].firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 5), "More stands in the header")
        XCTAssertFalse(app.buttons["Show screen"].exists, "the view switch is folded into More")
        XCTAssertFalse(app.buttons["agentApps"].exists, "Apps is folded into More")
        shot("herdr-find-0-bar")
        more.tap()
        let find = app.buttons["Find in Chat"]
        XCTAssertTrue(find.waitForExistence(timeout: 5), "Find in Chat is under More")
        XCTAssertTrue(app.buttons["Files"].exists, "and so are the apps")
        XCTAssertTrue(app.buttons["Show Screen"].exists, "and the view switch")
        shot("herdr-find-0-more")
        find.tap()

        let field = app.textFields["agentFindField"]
        XCTAssertTrue(field.waitForExistence(timeout: 5), "the find bar comes up")
        sleep(1)
        XCTAssertTrue(field.value(forKey: "hasKeyboardFocus") as? Bool ?? false, "the field has the keyboard")
        field.typeText("slice")
        let count = app.staticTexts["agentFindCount"]
        XCTAssertTrue(count.waitForExistence(timeout: 5))
        // c4 twice, c7 twice; the quote on c6 is its card, not the bubble.
        XCTAssertEqual(count.label, "4/4", "starts at the latest match")
        usleep(600_000)
        XCTAssertTrue(app.descendants(matching: .any).matching(identifier: "findMarkCurrent").firstMatch.exists, "the current match is marked")
        XCTAssertTrue(app.descendants(matching: .any).matching(identifier: "findMark").firstMatch.exists, "the other matches are marked")
        shot("herdr-find-1-latest")

        app.buttons["Previous Match"].tap()
        XCTAssertEqual(count.label, "3/4")
        app.buttons["Previous Match"].tap()
        app.buttons["Previous Match"].tap()
        XCTAssertEqual(count.label, "1/4")
        usleep(600_000)
        shot("herdr-find-2-first")
        // Round the end, and Return walks back.
        app.buttons["Previous Match"].tap()
        XCTAssertEqual(count.label, "4/4")
        app.buttons["Next Match"].tap()
        XCTAssertEqual(count.label, "1/4")

        // A curly quote typed finds the straight one written.
        field.clearAndType("didn\u{2019}t")
        // c6 and c7 both say "didn't"; scrolled up, a new query starts at the first.
        XCTAssertEqual(count.label, "1/2")
        field.clearAndType("zzqx")
        XCTAssertEqual(count.label, "No matches")
        shot("herdr-find-3-none")

        app.buttons["agentFindDone"].tap()
        sleep(1)
        XCTAssertFalse(field.exists, "Done closes the bar")
        XCTAssertFalse(app.descendants(matching: .any).matching(identifier: "findMark").firstMatch.exists, "and its marks")
        XCTAssertTrue(app.textViews.firstMatch.isHittable, "the composer is back")
        shot("herdr-find-4-closed")

        // ⌘F from a hardware keyboard opens it again (reported, not asserted:
        // the simulator's key events don't always reach the app).
        app.typeKey("f", modifierFlags: .command)
        print("HERDR_FIND_CMD_F", field.waitForExistence(timeout: 3) ? "opened" : "did not open")
    }
}

private extension XCUIElement {
    func clearAndType(_ text: String) {
        let current = value as? String ?? ""
        typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: current.count) + text)
    }
}
