import XCTest

/// The board's two taps, on the wide board an iPad or an opened-out Duo
/// shows: the To do column's + opens New Card, and a card opens its page.
/// Both once did nothing (2026-11-25). Then a scroll down a column must not
/// open a card, and a card still drags to another column.
/// ALMA_DEV_DUO=1 runs it in the Duo's own containers (DuoHome),
/// ALMA_DEV_BOARD_REAL=1 inside the app's own ThreadsView, and
/// BOARD_TAP_LANDSCAPE=1 on an iPhone held sideways: the phone's idiom at
/// a regular width, as an opened-out Duo is, where the columns were drawn
/// below where they took touches.
/// Shots go to DESIGN_SHOTS_DIR when it is set.
final class BoardTapUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func launch() -> XCUIApplication {
        let app = XCUIApplication()
        var env = ["ALMA_DEV_SCREEN": "board", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_BOARD_SETTLE": "600"]
        let mine = ProcessInfo.processInfo.environment
        for key in ["ALMA_DEV_DUO", "ALMA_DEV_DUO_WIDE", "ALMA_DEV_BOARD_REAL", "ALMA_DEV_BOARD_HOME"] { if let v = mine[key] { env[key] = v } }
        app.launchEnvironment = env
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", "dark"]
        app.launch()
        return app
    }

    private func card(_ app: XCUIApplication, _ title: String) -> XCUIElement {
        app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", title)).firstMatch
    }

    /// The To do column's +, not the bar's: the lowest "Add Card" on screen.
    private func columnAdd(_ app: XCUIApplication) -> XCUIElement? {
        app.buttons.matching(identifier: "Add Card").allElementsBoundByIndex
            .filter { $0.exists && $0.isHittable }
            .max { $0.frame.minY < $1.frame.minY }
    }

    /// A tap where a finger would land: down and up at one point.
    private func tap(_ app: XCUIApplication, _ e: XCUIElement) {
        let f = e.frame
        app.coordinate(withNormalizedOffset: .zero)
            .withOffset(CGVector(dx: f.midX, dy: f.midY)).tap()
    }

    func testColumnAddAndCardOpen() throws {
        let app = launch()
        // BOARD_TAP_LANDSCAPE=1: a phone held sideways, regular width as an
        // opened-out Duo is: the phone's idiom under the wide board.
        if ProcessInfo.processInfo.environment["BOARD_TAP_LANDSCAPE"] == "1" {
            XCUIDevice.shared.orientation = .landscapeLeft
            sleep(3)
            let hide = app.buttons["Hide Sidebar"].firstMatch
            if hide.waitForExistence(timeout: 8) { hide.tap(); sleep(1) }
        }
        // Opened as a person opens it: the agents list's More menu, Boards.
        if ProcessInfo.processInfo.environment["ALMA_DEV_BOARD_HOME"] == "1" {
            sleep(4)
            let side = app.buttons["Show Sidebar"].firstMatch
            if side.waitForExistence(timeout: 10) { side.tap(); sleep(1) }
            shot("tap-start")
            let more = app.buttons["More"].firstMatch
            XCTAssertTrue(more.waitForExistence(timeout: 30), "no agents list")
            sleep(2)
            more.tap()
            let boards = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Boards'")).firstMatch
            XCTAssertTrue(boards.waitForExistence(timeout: 10), "no Boards in the menu")
            boards.tap()
        }
        XCTAssertTrue(card(app, "Add a dark variant of the app icon").waitForExistence(timeout: 30), "the board didn't open")
        sleep(1)
        shot("tap-board")

        // The column's +.
        let add = try XCTUnwrap(columnAdd(app), "no + on the To do column")
        XCTAssertGreaterThan(add.frame.minY, app.navigationBars.firstMatch.frame.maxY - 1, "that + is the bar's")
        tap(app, add)
        let title = app.textFields["Title"].firstMatch
        XCTAssertTrue(title.waitForExistence(timeout: 5), "the column's + opened nothing")
        sleep(1)
        shot("tap-add-card")
        app.buttons["Cancel"].firstMatch.tap()
        XCTAssertTrue(title.waitForNonExistence(timeout: 5))
        sleep(1)

        // A card.
        let c = card(app, "Fix the iOS archive")
        XCTAssertTrue(c.waitForExistence(timeout: 5))
        tap(app, c)
        let page = app.navigationBars["In progress"].firstMatch
        XCTAssertTrue(page.waitForExistence(timeout: 5), "the card opened nothing")
        sleep(1)
        shot("tap-card-detail")
        app.buttons["Done"].firstMatch.tap()
        XCTAssertTrue(page.waitForNonExistence(timeout: 5))
        sleep(1)

        // A scroll down a column opens nothing.
        let todo = card(app, "Speed up thread search on big histories")
        let from = todo.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        from.press(forDuration: 0.05, thenDragTo: from.withOffset(CGVector(dx: 0, dy: 220)))
        sleep(1)
        XCTAssertFalse(app.textFields["Title"].firstMatch.exists, "a scroll opened a card")
        XCTAssertFalse(app.navigationBars["To do"].firstMatch.exists, "a scroll opened a card")

        // A card still drags into another column.
        let moving = card(app, "Japanese strings for the boards page")
        let target = card(app, "Group the settings by use")
        let before = moving.frame
        // Lifted, then moved at once: on an iPhone a longer hold opens the
        // card's menu all the way, and a drag from there goes nowhere.
        moving.press(forDuration: 0.5, thenDragTo: target, withVelocity: .default, thenHoldForDuration: 0.5)
        sleep(2)
        let after = card(app, "Japanese strings for the boards page").frame
        shot("tap-dragged")
        XCTAssertGreaterThan(after.minX, before.maxX, "the card didn't drag into Review")
    }
}
