import XCTest

/// New Tab offers omp (oh-my-pi) beside pi, with pi's mark.
final class HerdrNewTabOmpUITests: XCTestCase {
    func testNewTabOffersOmp() throws {
        let env = ProcessInfo.processInfo.environment
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launch()
        let newTab = app.buttons["New Tab"].firstMatch
        XCTAssertTrue(newTab.waitForExistence(timeout: 30), "no New Tab button")
        newTab.tap()
        let omp = app.buttons["omp"].firstMatch
        XCTAssertTrue(omp.waitForExistence(timeout: 10), "New Tab doesn't list omp")
        XCTAssertTrue(app.buttons["pi"].firstMatch.exists, "New Tab doesn't list pi")
        if let dir = env["DESIGN_SHOTS_DIR"] {
            sleep(1)
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("new-tab-omp.png"))
        }
    }
}
