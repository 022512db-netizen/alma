import XCTest

/// A question with more choices than the card has room for: the choices
/// scroll inside the card, under the question, and the first and the last
/// can both be reached. The card grew past the top of the screen instead,
/// and its first choices could not be tapped (Discord: Sam).
final class HerdrAskManyChoicesUITests: XCTestCase {
    private static let screen = """
    Which model should run the nightly migration job?

    ❯ 1. Alpha
      2. Bravo
      3. Charlie
      4. Delta
      5. Echo
      6. Foxtrot
      7. Golf
      8. Hotel
      9. India
      10. Juliett
      11. Kilo
      12. Lima
      13. Mike
      14. November
      15. Oscar
      16. Papa
      17. Quebec
      18. Romeo
      19. Sierra
      20. Tango
      21. Uniform
      22. Victor

    Enter to select · ↑/↓ to navigate · Esc to cancel
    """

    private func save(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func button(_ app: XCUIApplication, _ label: String) -> XCUIElement {
        app.buttons.matching(NSPredicate(format: "label CONTAINS %@", label)).firstMatch
    }

    /// A drag in the middle of the screen, where the choices are.
    private func drag(_ app: XCUIApplication, from: CGFloat, to: CGFloat) {
        let w = app.windows.firstMatch
        w.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: from))
            .press(forDuration: 0.05, thenDragTo: w.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: to)))
        sleep(1)
    }

    func testEveryChoiceIsReachable() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1",
                                 "ALMA_DEV_HERDR_SCREEN": Self.screen]
        app.launch()
        let first = button(app, "Alpha")
        XCTAssertTrue(first.waitForExistence(timeout: 30), "the question isn't shown")
        sleep(1)
        save("many-1-top")
        let question = app.staticTexts["Which model should run the nightly migration job?"].firstMatch
        XCTAssertTrue(question.isHittable, "the question is off the screen")
        XCTAssertTrue(first.isHittable, "the first choice is out of reach")
        XCTAssertGreaterThanOrEqual(question.frame.minY, app.windows.firstMatch.frame.minY, "the card runs past the top")

        let last = button(app, "Victor")
        XCTAssertFalse(last.isHittable, "every choice fits; the fixture doesn't test scrolling")
        for _ in 0..<10 where !last.isHittable {
            drag(app, from: 0.65, to: 0.3)
        }
        save("many-2-scrolled")
        XCTAssertTrue(last.isHittable, "the last choice is out of reach")
        XCTAssertTrue(question.isHittable, "the question scrolled away with the choices")

        for _ in 0..<10 where !first.isHittable {
            drag(app, from: 0.3, to: 0.65)
        }
        XCTAssertTrue(first.isHittable, "the first choice can't be scrolled back to")
    }
}
