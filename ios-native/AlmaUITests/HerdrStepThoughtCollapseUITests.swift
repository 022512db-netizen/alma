import XCTest

/// Each "Thought for Ns" header inside an expanded Herdr steps rail collapses
/// and re-expands its own thought on tap without collapsing sibling thoughts
/// or breaking tool rows — even when a multiline `.textSelection(.enabled)`
/// thinking body sits directly below the header on iOS 26/27.
@MainActor
final class HerdrStepThoughtCollapseUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    func testInlineStepThoughtsCollapseAndReexpandIndependently() {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_SCREEN": "herdr",
            "ALMA_DEV_HERDR_OPEN": "p3",
            "ALMA_DEV_HERDR_THOUGHTS": "1",
        ]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()

        let steps = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Ran 2 commands'")).firstMatch
        XCTAssertTrue(steps.waitForExistence(timeout: 30), "steps header missing:\n\(app.debugDescription)")
        steps.tap()

        let body1 = app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'Discovered exact string matches'")).firstMatch
        let body2 = app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'The binary points directly'")).firstMatch
        XCTAssertTrue(body1.waitForExistence(timeout: 5), "first thought body did not open")
        XCTAssertTrue(body2.waitForExistence(timeout: 5), "second thought body did not open")

        let thought1 = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Thought for 19s'")).firstMatch
        let thought2 = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Thought for 22s'")).firstMatch
        XCTAssertTrue(thought1.waitForExistence(timeout: 5), "Thought for 19s header missing")
        XCTAssertTrue(thought2.waitForExistence(timeout: 5), "Thought for 22s header missing")

        // Tap directly over the label text of thought 1: collapses only thought 1.
        let f1 = thought1.frame
        app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: f1.minX + 36, dy: f1.midY)).tap()
        XCTAssertTrue(body1.waitForNonExistence(timeout: 3), "Thought for 19s did not collapse on tap")
        XCTAssertTrue(body2.exists, "collapsing thought 1 must keep thought 2 open")

        // Tap thought 1 again: re-expands cleanly.
        let f1Closed = thought1.frame
        app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: f1Closed.minX + 36, dy: f1Closed.midY)).tap()
        XCTAssertTrue(body1.waitForExistence(timeout: 3), "Thought for 19s did not re-expand on second tap")

        // Tap near the bottom edge of thought 2's header (closest to its selectable body).
        let f2 = thought2.frame
        app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: f2.minX + 36, dy: f2.maxY - 1)).tap()
        XCTAssertTrue(body2.waitForNonExistence(timeout: 3), "Thought for 22s did not collapse when tapped near its bottom edge")
        XCTAssertTrue(body1.exists, "collapsing thought 2 must keep thought 1 open")

        // Tool rows in the same expanded group remain interactive.
        let bash2 = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Bash'")).allElementsBoundByIndex.last
        XCTAssertNotNil(bash2)
        bash2?.tap()
        let bashOut = app.staticTexts.matching(NSPredicate(format: "label CONTAINS '9828'")).firstMatch
        XCTAssertTrue(bashOut.waitForExistence(timeout: 3), "Bash output did not expand")

        // Outer steps header still folds the entire run.
        steps.tap()
        XCTAssertTrue(thought1.waitForNonExistence(timeout: 3), "outer steps group did not collapse")
    }
}
