import XCTest

/// Settings → Advanced → Connection route (Automatic / Skip Tailscale /
/// Relay only), written to DESIGN_SHOTS_DIR.
final class SettingsRouteShotsUITests: XCTestCase {
    private func save(_ name: String) {
        let env = ProcessInfo.processInfo.environment
        guard let dir = env["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testConnectionRoutePicker() throws {
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "settings", "ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launchArguments += ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        app.launch()
        XCTAssertTrue(app.navigationBars.firstMatch.waitForExistence(timeout: 20))
        sleep(1)
        save("route-0-top")
        let advanced = app.buttons["高级"]
        for _ in 0..<8 where !(advanced.exists && advanced.isHittable) { app.swipeUp() }
        XCTAssertTrue(advanced.exists, "no Advanced row")
        if !app.staticTexts["连接线路"].exists { advanced.tap() }
        let row = app.buttons["连接线路"].exists ? app.buttons["连接线路"] : app.staticTexts["连接线路"]
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        app.swipeUp()
        sleep(1)
        save("route-1-advanced")
        row.tap()
        let skip = app.buttons["不走 Tailscale"]
        XCTAssertTrue(skip.waitForExistence(timeout: 5))
        sleep(1)
        save("route-2-menu")
        skip.tap()
        sleep(1)
        save("route-3-picked")
        XCTAssertTrue(app.staticTexts["不走 Tailscale"].exists || app.buttons["连接线路, 不走 Tailscale"].exists)
    }
}
