import XCTest

/// A turn's fold-all button under its user message (ALMA_DEV_SCREEN=design,
/// ALMA_DEV_DESIGN_FOLD=1): the turn's two activity segments, in two
/// replies, open at once, then fold at once. PNGs go
/// to DESIGN_SHOTS_DIR (pass it as TEST_RUNNER_DESIGN_SHOTS_DIR); the folds
/// are checked either way.
final class TurnFoldShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    /// The fold turn is the last one; an earlier turn of the fixture has
    /// two segments too, so take the lowest button of that name.
    private func last(_ app: XCUIApplication, _ label: String) -> XCUIElement? {
        app.buttons.matching(NSPredicate(format: "label == %@", label)).allElementsBoundByIndex.max { $0.frame.minY < $1.frame.minY }
    }

    private func text(_ app: XCUIApplication, _ s: String) -> XCUIElement {
        app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", s)).firstMatch
    }

    func testFoldAll() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_DESIGN_FOLD": "1"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.buttons["Expand all"].firstMatch.waitForExistence(timeout: 30), "a turn of two segments has the button")
        sleep(1)
        let expand = try XCTUnwrap(last(app, "Expand all"))
        XCTAssertFalse(text(app, "read the test first").exists, "history opens folded")
        shot("turn-fold-ios-collapsed")

        expand.tap()
        XCTAssertTrue(text(app, "read the test first").waitForExistence(timeout: 3), "the first segment opened")
        XCTAssertTrue(text(app, "the lock belongs in Get").exists, "the second segment opened too")
        sleep(1)
        shot("turn-fold-ios-expanded")

        let collapse = try XCTUnwrap(last(app, "Collapse all"), "with the turn open the button folds")
        collapse.tap()
        sleep(1)
        XCTAssertFalse(text(app, "read the test first").exists, "Collapse all folded the first segment")
        XCTAssertFalse(text(app, "the lock belongs in Get").exists, "and the second")

        // A segment's own header still toggles just itself, and then the
        // button folds. Earlier turns have headers too: take the one on the
        // button's line.
        let fold = try XCTUnwrap(last(app, "Expand all"), "with the turn folded the button opens")
        // The button is under the user message, above the turn's first header.
        let user = text(app, "Fix the flaky cache test")
        XCTAssertTrue(fold.frame.minY >= user.frame.maxY - 4, "the button sits under the user message")
        let headers = app.buttons.matching(NSPredicate(format: "label == %@", "Expand activity")).allElementsBoundByIndex
        let header = try XCTUnwrap(headers.filter { $0.frame.minY > fold.frame.midY }.min { $0.frame.minY < $1.frame.minY }, "the first segment's header")
        header.tap()
        sleep(1)
        XCTAssertTrue(text(app, "read the test first").exists, "the header opened its own segment")
        XCTAssertFalse(text(app, "the lock belongs in Get").exists, "and only its own")
        XCTAssertNotNil(last(app, "Collapse all"), "one open segment makes the button fold")
    }
}
