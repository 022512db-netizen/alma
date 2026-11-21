import XCTest

/// A subagent's row opens its log on the first tap, every time. The row's
/// face, shimmer and clock redraw every frame; inside the button's label
/// that churn cancelled the press, and people tapped again and again
/// (X: "从主会话点进子会话非常难点进去…通常要点很多次").
final class HerdrSubagentTapUITests: XCTestCase {
    func testSubagentRowOpensOnFirstTap() throws {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p4",
            "ALMA_DEV_SUBAGENTS": "3", "ALMA_DEV_SUBAGENTS_OPEN": "1",
        ]
        app.launch()
        let done = app.buttons.matching(NSPredicate(format: "label IN {'Done', '完成'}")).firstMatch
        for (i, title) in ["Find where the working bar is drawn", "Reproduce the duplicate screenshot", "Design the subagent tray"].enumerated() {
            for round in 0..<3 {
                let row = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", title)).firstMatch
                if !row.waitForExistence(timeout: 30) {
                    XCTFail("row \(i) isn't there"); return
                }
                // A finger rests a moment; a synthetic tap is too quick to be cancelled.
                row.press(forDuration: 0.25)
                XCTAssertTrue(done.waitForExistence(timeout: 2), "row \(i), round \(round): the first tap didn't open the log")
                done.tap()
                XCTAssertTrue(done.waitForNonExistence(timeout: 5))
            }
        }
    }
}

/// A subagent's card in the transcript opens its log on the first tap: the
/// pane presents it, not the card, which the streaming transcript rebuilds.
final class HerdrSubagentCardUITests: XCTestCase {
    func testSubagentCardOpensOnFirstTap() throws {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p4",
            "ALMA_DEV_HERDR_SUBAGENT_CARD": "1",
        ]
        app.launch()
        let done = app.buttons.matching(NSPredicate(format: "label IN {'Done', '完成'}")).firstMatch
        let log = app.staticTexts["Four menu tests, all in MenuUITests."]
        let launched = Date.now
        for round in 0..<3 {
            let card = app.buttons.matching(NSPredicate(format: "label == 'Agent' AND identifier != 'BackButton'")).firstMatch
            if !card.waitForExistence(timeout: 30) {
                XCTFail("no subagent card"); return
            }
            card.press(forDuration: 0.25)
            XCTAssertTrue(done.waitForExistence(timeout: 2), "round \(round): the first tap didn't open the log")
            XCTAssertTrue(log.waitForExistence(timeout: 5), "round \(round): the log didn't load")
            if round == 0 {
                // The agent goes on: new steps push the card out of the live
                // tail (the fixture adds them 20 s in). The log stays open.
                while Date.now.timeIntervalSince(launched) < 30 { sleep(1) }
                XCTAssertTrue(done.exists, "the log closed when the card left the live steps")
                done.tap()
                XCTAssertTrue(done.waitForNonExistence(timeout: 5))
                // The card is folded away now; open the steps to reach it again.
                let steps = app.buttons.matching(NSPredicate(format: "label CONTAINS '子 Agent' OR label CONTAINS 'subagent'")).firstMatch
                XCTAssertTrue(steps.waitForExistence(timeout: 5))
                steps.tap()
                continue
            }
            done.tap()
            XCTAssertTrue(done.waitForNonExistence(timeout: 5))
        }
    }
}
