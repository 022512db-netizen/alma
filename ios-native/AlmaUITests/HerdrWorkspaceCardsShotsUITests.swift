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

    /// Every card's long press opens that card's own menu: as list rows two
    /// cards share a row, and the row gave a press on the right card the
    /// left one's menu (cumora's brought up "Mute airpods").
    func testEachCardOpensItsOwnMenu() throws {
        let app = XCUIApplication()
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-agents.workspaceStyle", "cards"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_APPEARANCE": "light", "ALMA_DEV_HERDR_SPACES": "1"]
        app.launch()
        let more = app.buttons["agentsWorkspaceCardsMore"].firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 30))
        more.tap()
        sleep(1)
        shot("menus-open-grid")
        for name in ["alma", "magpie", "website", "nextai-translator", "x-rewind", "x-hands", "naive-ai", "glean", "airpods", "cumora"] {
            // The card itself: a working agent's row below carries the same name.
            let card = app.buttons["agentsWorkspaceCard-\(name)"].firstMatch
            XCTAssertTrue(card.waitForExistence(timeout: 5), name)
            card.press(forDuration: 1.0)
            let mine = app.buttons.matching(NSPredicate(format: "label == %@ OR label == %@", "Mute \(name)", "Unmute \(name)")).firstMatch
            if !mine.waitForExistence(timeout: 5) {
                let shown = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Mute' OR label BEGINSWITH 'Unmute'")).allElementsBoundByIndex.map { $0.label }
                XCTFail("\(name)'s press opened \(shown)")
                shot("menu-wrong-\(name)")
            }
            if name == "cumora" { shot("menu-cumora") }
            app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.1)).tap()
            XCTAssertTrue(mine.waitForNonExistence(timeout: 5), name)
        }
        app.terminate()
    }

    /// Beside an open Duo's rail the cards start where the rows under them
    /// do: the list's leading margin is gone there, and cards that cleared
    /// their row insets ran to the screen's edge (yetone: "贴边了"). Run on
    /// an iPhone Duo simulator (the rail); skipped elsewhere.
    func testCardsClearTheEdgeBesideTheRail() throws {
        XCUIDevice.shared.orientation = .portrait
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", "dark", "-agents.workspaceStyle", "cards"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "board", "ALMA_DEV_BOARD_REAL": "1", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_HERDR_MANY": "1", "ALMA_DEV_HERDR_SPACES": "1", "ALMA_DEV_LEGION": "1", "ALMA_DEV_DUO": "1", "ALMA_DEV_BOARD_HOME": "chats"]
        app.launch()
        let show = app.buttons["Show Sidebar"].firstMatch
        if show.waitForExistence(timeout: 20) {
            sleep(1)
            show.tap()
            sleep(1)
        }
        let herdr = (app.sideTab("herdr").exists ? app.sideTab("herdr") : nil) ?? app.buttons.matching(NSPredicate(format: "label == %@", "Agents")).allElementsBoundByIndex.first { $0.isHittable }
        try XCTUnwrap(herdr, "no herdr button in the list's bar").tap()
        func cards(_ e: XCUIElement) -> XCUIElementQuery { e.buttons.matching(NSPredicate(format: "identifier BEGINSWITH 'agentsWorkspaceCard-'")) }
        XCTAssertTrue(cards(app).firstMatch.waitForExistence(timeout: 30), "no workspace cards")
        sleep(3)
        shot("cards-rail")
        let window = app.windows.firstMatch.frame
        let shown = cards(app).allElementsBoundByIndex.filter { $0.isHittable }
        let left = shown.map { $0.frame.minX }.min() ?? 0
        let right = shown.map { $0.frame.maxX }.max() ?? 0
        // Boards / Legion and the chats: rows of text with no card in them.
        let texts = app.cells.allElementsBoundByIndex.filter { $0.isHittable && !cards($0).firstMatch.exists }
            .compactMap { $0.staticTexts.allElementsBoundByIndex.first { $0.frame.width > 0 } }
        let textLeft = try XCTUnwrap(texts.map { $0.frame.minX }.min(), "no rows under the cards")
        print("CARDSRAIL cards \(left)...\(right) textLeft \(textLeft) window \(window)")
        try XCTSkipIf(window.width > 600, "not a Duo's list beside the rail")
        XCTAssertGreaterThanOrEqual(left, 12, "the cards run to the screen's edge: \(left)")
        XCTAssertEqual(left, textLeft, accuracy: 2, "the cards don't start where the rows do")
        app.terminate()
    }

    /// The boards and the legion are on the line "N More" is on, under the
    /// cards: a full-width row each pushed the chats a third of a page down
    /// (yetone: "太占据视觉空间了"). Each opens its own page, and "N More"
    /// still opens the grid.
    func testLinksShareTheLineWithMore() throws {
        for style in ["cards", "chips"] {
            let app = XCUIApplication()
            app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", "dark", "-agents.workspaceStyle", style]
            app.launchEnvironment = ["ALMA_DEV_SCREEN": "board", "ALMA_DEV_BOARD_HOME": "1", "ALMA_DEV_NO_SAFE_MODE": "1",
                                     "ALMA_DEV_HERDR_SPACES": "1", "ALMA_DEV_LEGION": "1"]
            app.launch()
            let boards = app.buttons["agentsBoards"].firstMatch, legion = app.buttons["agentsLegion"].firstMatch
            XCTAssertTrue(boards.waitForExistence(timeout: 30), "no Boards")
            XCTAssertTrue(legion.waitForExistence(timeout: 10), "no Legion")
            sleep(2)
            shot("links-\(style)")
            print("LINKS \(style) boards \(boards.frame) legion \(legion.frame)")
            XCTAssertEqual(boards.frame.midY, legion.frame.midY, accuracy: 1, "\(style): the links aren't side by side")
            XCTAssertGreaterThanOrEqual(boards.frame.height, 40, "\(style): too small for a finger")
            if style == "cards" {
                let more = app.buttons["agentsWorkspaceCardsMore"].firstMatch
                XCTAssertTrue(more.exists)
                XCTAssertEqual(more.frame.midY, boards.frame.midY, accuracy: 2, "N More isn't on the links' line")
                XCTAssertGreaterThanOrEqual(more.frame.minX, legion.frame.maxX)
                let folded = boards.frame.midY
                more.tap()
                sleep(1)
                shot("links-\(style)-open")
                XCTAssertGreaterThan(boards.frame.midY, folded + 40, "N More didn't open the grid")
                more.tap()
                sleep(1)
                XCTAssertEqual(boards.frame.midY, folded, accuracy: 1)
            }
            legion.tap()
            XCTAssertTrue(app.navigationBars["Legion"].firstMatch.waitForExistence(timeout: 10) || app.staticTexts["Web"].firstMatch.exists, "Legion didn't open")
            sleep(1)
            shot("links-\(style)-legion")
            app.navigationBars.buttons.firstMatch.tap()
            XCTAssertTrue(boards.waitForExistence(timeout: 10))
            sleep(1)
            boards.tap()
            XCTAssertTrue(app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH 'Add a dark variant of the app icon'")).firstMatch.waitForExistence(timeout: 10), "Boards didn't open the board")
            app.terminate()
        }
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
