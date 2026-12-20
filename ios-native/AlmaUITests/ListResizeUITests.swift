import XCTest

/// The list column's grip on an iPad (ALMA_DEV_SCREEN=threads): the column
/// follows a drag and keeps the width when the finger lifts, across a
/// relaunch too; it stops at its narrowest; a double-tap brings back the
/// standard width. On iPadOS 26+ the split view kept the list at 320 and
/// the column moved under no finger at all.
final class ListResizeUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    private func launch(reset: Bool, herdr: Bool = false) -> XCUIApplication {
        XCUIDevice.shared.orientation = .landscapeLeft
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"] + (reset ? ["-threadListWidth", "0"] : [])
        app.launchEnvironment = herdr
            ? ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_HERDR_SPLIT": "1", "ALMA_DEV_HERDR_OPEN": "p3", "ALMA_DEV_NO_SAFE_MODE": "1"]
            : ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launch()
        if !herdr {
            let row = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS 'Fix the iOS archive on CI'")).firstMatch
            XCTAssertTrue(row.waitForExistence(timeout: 30), "no chat list")
            row.tap()
        }
        XCTAssertTrue(handle(app).waitForExistence(timeout: 30), "no grip on the list's edge")
        sleep(1)
        return app
    }

    private func handle(_ app: XCUIApplication) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: "label == 'Resize list'")).firstMatch
    }

    private func drag(_ app: XCUIApplication, by dx: CGFloat) {
        let a = handle(app).coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        a.press(forDuration: 0.3, thenDragTo: a.withOffset(CGVector(dx: dx, dy: 0)), withVelocity: 150, thenHoldForDuration: 0.3)
        sleep(1)
    }

    func testColumnFollowsTheGrip() {
        var app = launch(reset: true)
        let start = handle(app).frame.maxX

        drag(app, by: 100)
        let wide = handle(app).frame.maxX
        XCTAssertEqual(wide, start + 100, accuracy: 10, "the column didn't follow the drag (\(start) → \(wide))")

        app.terminate()
        app = launch(reset: false)
        XCTAssertEqual(handle(app).frame.maxX, wide, accuracy: 4, "the dragged width wasn't kept across a launch")

        // At most 80 narrower than the standard 340: the list stops at 260.
        drag(app, by: -260)
        XCTAssertEqual(handle(app).frame.maxX, start - 80, accuracy: 10, "the column didn't stop at its narrowest")

        handle(app).doubleTap()
        sleep(1)
        XCTAssertEqual(handle(app).frame.maxX, start, accuracy: 4, "double-tap didn't bring back the standard width")
    }

    /// herdr's agents list in the same column (the reported case): the
    /// drag reaches the split view without rebuilding the page, the bar
    /// folds once the finger lifts under 330, and the width is kept.
    func testAgentsListFollowsTheGrip() {
        let app = launch(reset: true, herdr: true)
        let start = handle(app).frame.maxX

        drag(app, by: 100)
        let wide = handle(app).frame.maxX
        XCTAssertEqual(wide, start + 100, accuracy: 10, "the agents list didn't follow the drag (\(start) → \(wide))")

        // Past the bar's fold (330) to the narrowest, 260.
        drag(app, by: -200)
        XCTAssertEqual(handle(app).frame.maxX, start - 80, accuracy: 10, "the agents list didn't stop at its narrowest")

        drag(app, by: 60)
        XCTAssertEqual(handle(app).frame.maxX, start - 20, accuracy: 10, "the agents list didn't follow a drag back out")
    }
}
