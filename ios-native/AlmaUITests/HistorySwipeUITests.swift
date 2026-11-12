import XCTest

/// A quick swipe on a composer's field walks through what was sent
/// (ComposerHistory), on the agent composer's text view and on the Alma
/// composer's resting field under the hold-to-talk zone, where the swipe
/// must not count as the tap that opens the keyboard.
final class HistorySwipeUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func check(_ app: XCUIApplication, field: String, label: String, file: StaticString = #filePath, line: UInt = #line) {
        let f = app.descendants(matching: .any).matching(identifier: field).firstMatch
        let shown = app.staticTexts[label]
        XCTAssertTrue(f.waitForExistence(timeout: 20), "no \(field)", file: file, line: line)
        func expect(_ want: String) {
            let p = NSPredicate(format: "label == %@", want)
            let ok = XCTNSPredicateExpectation(predicate: p, object: shown)
            XCTAssertEqual(XCTWaiter().wait(for: [ok], timeout: 3), .completed,
                           "\(field): want \(want), shows \(shown.label)", file: file, line: line)
        }
        expect("-")
        f.swipeUp(velocity: .fast)
        expect("third")
        f.swipeUp(velocity: .fast)
        expect("second")
        f.swipeDown(velocity: .fast)
        expect("third")
        f.swipeDown(velocity: .fast)
        expect("-")
        f.swipeDown(velocity: .fast)
        expect("-")
    }

    func testSwipeWalksHistory() {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "historyswipe", "ALMA_DEV_HISTORY": "first|second|third"]
        app.launch()
        check(app, field: "dev.agentField", label: "dev.agentText")
        check(app, field: "dev.almaField", label: "dev.almaText")
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        XCTAssertEqual(app.staticTexts["dev.taps"].label, "taps 0", "a swipe on the resting field counted as a tap")
    }
}
