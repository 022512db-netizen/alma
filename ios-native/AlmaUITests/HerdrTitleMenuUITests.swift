import XCTest

/// The pane's name is the bar's own title on iOS 26, its status under it,
/// and a tap on its name opens Restart as before.
final class HerdrTitleMenuUITests: XCTestCase {
    func testTitleMenu() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p2"]
        app.launch()
        let bar = app.navigationBars["Ship relay 1.4"]
        XCTAssertTrue(bar.waitForExistence(timeout: 30), "no bar titled with the pane")
        sleep(1)
        bar.coordinate(withNormalizedOffset: CGVector(dx: 0.47, dy: 0.3)).tap()
        sleep(1)
        let restart = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Restart' OR label BEGINSWITH '重启'")).firstMatch
        XCTAssertTrue(restart.waitForExistence(timeout: 5), "the title menu has no Restart")
    }
}
