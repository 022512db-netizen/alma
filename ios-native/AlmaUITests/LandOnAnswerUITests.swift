import XCTest

/// An unread reply opens at the start of its answer (ChatView.landOnAnswer),
/// with its thinking and tool calls folded above it, and the page is never
/// blank (Discord: Been — a history conversation opened to an empty page
/// unless its thinking was unfolded). ALMA_DEV_SCREEN=design with
/// ALMA_DEV_DESIGN_LAND=1. PNGs go to DESIGN_SHOTS_DIR.
final class LandOnAnswerUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func onScreen(_ app: XCUIApplication, _ s: String) -> [XCUIElement] {
        let window = app.windows.firstMatch.frame
        return app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", s)).allElementsBoundByIndex
            .filter { $0.exists && $0.frame.intersects(window) && $0.frame.height > 0 }
    }

    private func land(long: Int, name: String) throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_DESIGN_LAND": "1", "ALMA_DEV_DESIGN_LONG": String(long)]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.navigationBars.firstMatch.waitForExistence(timeout: 30))
        // The landing waits 350ms, then scrolls twice 250ms apart.
        sleep(3)
        shot("land-\(name)")
        let window = app.windows.firstMatch.frame
        let start = onScreen(app, "LANDING START")
        XCTAssertFalse(start.isEmpty && onScreen(app, "Paragraph").isEmpty, "a blank page: no row of the answer on screen")
        let first = try XCTUnwrap(start.first, "the page did not open at the answer's start")
        XCTAssertLessThan(first.frame.minY, window.midY, "the answer's start is not near the top: \(first.frame) in \(window)")
        XCTAssertFalse(onScreen(app, "Earlier question").contains { $0.frame.minY > first.frame.minY }, "history below the answer")
        // Still there a moment later: nothing moved it off.
        sleep(2)
        XCTAssertFalse(onScreen(app, "LANDING START").isEmpty && onScreen(app, "Paragraph").isEmpty, "the page went blank after landing")
        shot("land-\(name)-later")
    }

    func testLandsOnFoldedReply() throws { try land(long: 0, name: "short") }
    func testLandsOnFoldedReplyInLongHistory() throws { try land(long: 30, name: "long") }
}
