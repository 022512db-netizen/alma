import XCTest

/// A sent cite (ALMA_DEV_SCREEN=design, ALMA_DEV_DESIGN_CITE=1): the card
/// in the bubble, then tapped, the list at its source. PNGs go to
/// DESIGN_SHOTS_DIR (pass it as TEST_RUNNER_DESIGN_SHOTS_DIR); the card's
/// presence and its jump are checked either way.
final class CiteShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    func testCiteCard() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_DESIGN_CITE": "1"]
        app.launch()
        let card = app.descendants(matching: .any).matching(identifier: "citeCard").firstMatch
        XCTAssertTrue(card.waitForExistence(timeout: 30), "the cite shows as a card in the bubble")
        sleep(2)
        shot("cite-1-card")
        card.tap()
        // Mid-mark: the quoted words lit up in the source, not the row.
        usleep(700_000)
        shot("cite-2-jumped")
        XCTAssertTrue(app.descendants(matching: .any).matching(identifier: "citeMark").firstMatch.exists,
                      "the passage itself is marked in the source")
        // Faded out: gone.
        sleep(2)
        shot("cite-3-after")
        XCTAssertFalse(app.descendants(matching: .any).matching(identifier: "citeMark").firstMatch.exists,
                       "the mark goes once it has faded")
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'Three commits touched it'")).firstMatch.isHittable,
                      "the jump brings the quoted answer into view")
    }
}
