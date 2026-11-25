import XCTest

/// A card's chat (ALMA_DEV_SCREEN=board, ALMA_DEV_BOARD_PANE=p1): the board
/// context Alma adds under the task folds under the bubble and opens on a
/// tap, and the title menu leads to the card's board. Shots go to
/// DESIGN_SHOTS_DIR when it is set; BOARD_APPEARANCE=dark takes them dark.
final class BoardContextUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private var appearance: String { ProcessInfo.processInfo.environment["BOARD_APPEARANCE"] ?? "light" }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)-\(appearance).png"))
    }

    func testFoldedContextAndBoardMenu() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "board", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_BOARD_PANE": "p1"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", appearance]
        app.launch()
        // The chat is titled after its card, in the title chip.
        let title = app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH 'Fix the iOS archive'")).firstMatch
        XCTAssertTrue(title.waitForExistence(timeout: 30), "the card's chat didn't open")

        // The task shows; the context is one folded line under it.
        let ask = app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH 'The archive fails on CI'")).firstMatch
        let fold = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Board context'")).firstMatch
        for _ in 0..<6 where !(fold.exists && fold.isHittable) {
            app.swipeDown(velocity: .slow)
            usleep(400_000)
        }
        XCTAssertTrue(fold.waitForExistence(timeout: 5), "no Board context fold under the task")
        XCTAssertTrue(ask.exists, "the task isn't shown")
        XCTAssertFalse(ask.label.contains("[Board context]"), "the bubble shows the context")
        let detail = app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'You are the chat of card c4'")).firstMatch
        XCTAssertFalse(detail.exists, "the context shows before the fold is opened")
        sleep(1)
        shot("context-folded")

        fold.tap()
        XCTAssertTrue(detail.waitForExistence(timeout: 3), "the fold didn't open")
        sleep(1)
        shot("context-open")
        fold.tap()
        sleep(1)

        // The title menu leads to the board.
        title.tap()
        let board = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Alma'")).firstMatch
        XCTAssertTrue(board.waitForExistence(timeout: 5), "the title menu has no board")
        sleep(1)
        shot("chip-menu")
        board.tap()
        let onBoard = app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH 'Deflake the menu test' OR label BEGINSWITH 'Add a dark variant of the app icon'")).firstMatch
        XCTAssertTrue(onBoard.waitForExistence(timeout: 10), "the board didn't open")
        sleep(1)
        shot("board-from-chip")
    }
}
