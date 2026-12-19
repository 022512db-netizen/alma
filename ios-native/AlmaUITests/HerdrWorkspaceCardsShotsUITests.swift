import XCTest

/// The agents list with the workspace filter as Cards or Deck (agents.workspaceStyle)
/// against the stand-in Mac, light and dark, written as PNGs to
/// DESIGN_SHOTS_DIR (pass it as TEST_RUNNER_DESIGN_SHOTS_DIR). Skipped
/// without it.
final class HerdrWorkspaceCardsShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    func testShots() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        for look in ["light", "dark"] {
            let app = XCUIApplication()
            app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-agents.workspaceStyle", "cards"]
            app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_APPEARANCE": look]
            app.launch()
            XCTAssertTrue(app.staticTexts["magpie"].firstMatch.waitForExistence(timeout: 30))
            sleep(2)
            shot("cards-\(look)")
            app.staticTexts["magpie"].firstMatch.tap()
            sleep(2)
            shot("cards-magpie-\(look)")
            app.terminate()
        }
    }

    /// Many workspaces: "N More" opens the grid and "Show Less" closes it
    /// (the cards are the list's rows, so the list slides them), and a long
    /// press on a card brings up the menu the Mac's right click does.
    func testMoreAndMenu() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        let app = XCUIApplication()
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-agents.workspaceStyle", "cards"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_APPEARANCE": "light", "ALMA_DEV_HERDR_SPACES": "1"]
        app.launch()
        let more = app.buttons["agentsWorkspaceCardsMore"].firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 30))
        sleep(2)
        shot("more-closed")
        more.tap()
        usleep(120_000)
        shot("more-opening")
        sleep(1)
        shot("more-open")
        XCTAssertTrue(app.staticTexts["cumora"].firstMatch.exists)
        more.tap()
        sleep(1)
        shot("more-closed-again")

        app.staticTexts["magpie"].firstMatch.press(forDuration: 1.0)
        let rename = app.buttons["Rename…"].firstMatch
        XCTAssertTrue(rename.waitForExistence(timeout: 5))
        for item in ["Pin", "Folders…", "Close Workspace…"] {
            XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", item)).firstMatch.exists, item)
        }
        sleep(1)
        shot("menu")
        rename.tap()
        XCTAssertTrue(app.staticTexts["Rename Workspace"].firstMatch.waitForExistence(timeout: 5))
        sleep(1)
        shot("rename")
        app.terminate()
    }

    /// The same as a deck: the chosen space on top, then a tap deals the next.
    func testDeckShots() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        for look in ["light", "dark"] {
            let app = XCUIApplication()
            app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-agents.workspaceStyle", "deck"]
            app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_APPEARANCE": look]
            app.launch()
            let top = app.staticTexts["All Workspaces"].firstMatch
            XCTAssertTrue(top.waitForExistence(timeout: 30))
            sleep(2)
            shot("deck-\(look)")
            top.tap()
            sleep(2)
            shot("deck-next-\(look)")
            app.terminate()
        }
    }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }
}
