import XCTest

/// The model button in an agent chat: a new chat's (picked for its
/// start) and a running Claude Code chat's (sent as /model and /effort),
/// one menu, checked on the model and level that run. Written to
/// DESIGN_SHOTS_DIR.
final class AgentPickerMenuShotsUITests: XCTestCase {
    private func save(_ name: String) {
        let env = ProcessInfo.processInfo.environment
        guard let dir = env["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func launch(_ env: [String: String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = env.merging(["ALMA_DEV_NO_SAFE_MODE": "1"]) { a, _ in a }
        app.launchArguments += ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        app.launch()
        return app
    }

    private func openMenu(_ app: XCUIApplication, _ name: String) {
        let picker = app.buttons["agentPicker"].firstMatch
        XCTAssertTrue(picker.waitForExistence(timeout: 30), "\(name): no model button")
        XCTAssertFalse(app.buttons["launchModel"].exists, "\(name): the chips are gone")
        sleep(1)
        save("\(name)-1-composer")
        picker.tap()
        sleep(1)
        save("\(name)-2-menu")
        // The model and level that run are checked, never a Default row.
        XCTAssertFalse(app.buttons["默认"].exists, "\(name): a Default row")
    }

    func testNewChat() {
        openMenu(launch(["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_HERDR_NEWTAB": "w1"]), "picker-new")
    }

    func testRunningChat() {
        openMenu(launch(["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_HERDR_OPEN": "p3"]), "picker-running")
    }
}
