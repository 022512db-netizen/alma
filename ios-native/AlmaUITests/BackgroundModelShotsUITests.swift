import XCTest

/// Settings' background models (Discord: ajian): the tool model's and the
/// translation's page. A pick closes the page, and it opens again with the
/// check on what was picked. PNGs to DESIGN_SHOTS_DIR.
final class BackgroundModelShotsUITests: XCTestCase {
    private func save(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func launch(_ page: String, language: String = "en") -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "models", "ALMA_DEV_MODELS_PAGE": page, "ALMA_DEV_MODELS_MANY": "1", "ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launchArguments += ["-AppleLanguages", "(\(language))", "-AppleLocale", language == "en" ? "en_US" : "zh_CN"]
        app.launch()
        return app
    }

    func testToolModel() throws {
        continueAfterFailure = false
        XCUIDevice.shared.appearance = .light
        let app = launch("tool")
        let none = app.buttons["backgroundModel.none"]
        XCTAssertTrue(none.waitForExistence(timeout: 20))
        XCTAssertTrue(none.isSelected, "nothing is set, so the first row has the check")
        sleep(1)
        save("bg-1-tool")

        let field = app.searchFields.firstMatch
        XCTAssertTrue(field.exists)
        field.tap()
        field.typeText("haiku")
        let haiku = app.buttons.containing(NSPredicate(format: "label BEGINSWITH 'Claude Haiku 5.5'")).firstMatch
        XCTAssertTrue(haiku.waitForExistence(timeout: 5))
        XCTAssertFalse(none.exists)
        sleep(1)
        save("bg-2-search")
        field.typeText("zzz")
        sleep(1)
        save("bg-3-nothing")
        field.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 3))
        XCTAssertTrue(haiku.waitForExistence(timeout: 5))
        haiku.tap()
        XCTAssertTrue(field.waitForNonExistence(timeout: 5), "a pick closes the page")
    }

    func testTranslationModel() throws {
        continueAfterFailure = false
        XCUIDevice.shared.appearance = .dark
        defer { XCUIDevice.shared.appearance = .light }
        let app = launch("translation", language: "zh-Hans")
        XCTAssertTrue(app.buttons["backgroundModel.none"].waitForExistence(timeout: 20))
        sleep(1)
        save("bg-4-translation-zh-dark")
    }
}
