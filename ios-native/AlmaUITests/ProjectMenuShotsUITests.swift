import XCTest

/// The project header's context menu, with a long project name, written as
/// PNGs to DESIGN_SHOTS_DIR. Skipped without it.
final class ProjectMenuShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testProjectMenu() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        for (lang, locale) in [("en", "en_US"), ("zh-Hans", "zh_CN")] {
            let app = XCUIApplication()
            app.launchArguments = ["-AppleLanguages", "(\(lang))", "-AppleLocale", locale]
            app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1",
                                     "ALMA_DEV_THREADS_LAYOUT": "projects", "ALMA_DEV_THREADS_LONG_META": "1"]
            app.launch()
            let header = app.staticTexts["WoW-Macros-Forever"].firstMatch
            XCTAssertTrue(header.waitForExistence(timeout: 30))
            sleep(1)
            shot("project-list-\(lang)")
            header.press(forDuration: 1.2)
            sleep(2)
            shot("project-menu-\(lang)")
            let item = app.buttons[lang == "en" ? "New Chat" : "新对话"].firstMatch
            XCTAssertTrue(item.exists, "New Chat item")
            print("MENUITEM \(lang) frame=\(item.frame)")
            app.terminate()
        }
    }
}
