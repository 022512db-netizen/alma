import XCTest

/// Live translation of an agent's reply (p4's long English reply), against
/// the stand-in Mac forwarding to a real Alma (TRANSLATE_URL, passed as
/// TEST_RUNNER_TRANSLATE_URL), as PNGs to DESIGN_SHOTS_DIR. Skipped without
/// them.
final class LiveTranslateShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var env: [String: String] { ProcessInfo.processInfo.environment }

    private func shot(_ name: String) {
        guard let dir = env["DESIGN_SHOTS_DIR"] else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func run(_ mode: String, dark: Bool) throws {
        try XCTSkipIf(env["DESIGN_SHOTS_DIR"] == nil || env["TRANSLATE_URL"] == nil, "no DESIGN_SHOTS_DIR / TRANSLATE_URL")
        XCUIDevice.shared.appearance = dark ? .dark : .light
        let app = XCUIApplication()
        app.launchArguments = ["-liveTranslation.mode", mode]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p4",
                                 "ALMA_DEV_HERDR_LONG": "1", "ALMA_DEV_TRANSLATE_URL": env["TRANSLATE_URL"]!]
        app.launch()
        let reply = app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'before the menu has finished opening'")).firstMatch
        XCTAssertTrue(reply.waitForExistence(timeout: 30) || mode == "translation")
        // The translation: Chinese under (or in place of) the reply.
        let chinese = app.staticTexts.containing(NSPredicate(format: "label MATCHES '.*[\\u4e00-\\u9fff].*'")).firstMatch
        XCTAssertTrue(chinese.waitForExistence(timeout: 40), "no translation showed")
        sleep(3)
        shot("ios-lt-\(mode)-\(dark ? "dark" : "light")")
        app.terminate()
    }

    func testBilingualLight() throws { try run("bilingual", dark: false) }
    func testBilingualDark() throws { try run("bilingual", dark: true) }
    func testTranslationLight() throws { try run("translation", dark: false) }

    /// Translation off: a small button under the English reply translates it
    /// there, and a second tap puts the translation away (Been on Discord).
    func testOnDemandButton() throws {
        try XCTSkipIf(env["DESIGN_SHOTS_DIR"] == nil || env["TRANSLATE_URL"] == nil, "no DESIGN_SHOTS_DIR / TRANSLATE_URL")
        XCUIDevice.shared.appearance = .light
        let app = XCUIApplication()
        app.launchArguments = ["-liveTranslation.mode", "original"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p4",
                                 "ALMA_DEV_HERDR_LONG": "1", "ALMA_DEV_TRANSLATE_URL": env["TRANSLATE_URL"]!]
        app.launch()
        let button = app.buttons["Translate"].firstMatch
        XCTAssertTrue(button.waitForExistence(timeout: 30), "no translate button")
        let chinese = app.staticTexts.containing(NSPredicate(format: "label MATCHES '.*[\\u4e00-\\u9fff].*'")).firstMatch
        XCTAssertFalse(chinese.exists, "translated before the tap")
        shot("ios-lt-ondemand-before")
        button.tap()
        XCTAssertTrue(chinese.waitForExistence(timeout: 40), "no translation showed")
        sleep(2)
        shot("ios-lt-ondemand-after")
        let hide = app.buttons["Hide translation"].firstMatch
        XCTAssertTrue(hide.exists)
        hide.tap()
        sleep(1)
        XCTAssertFalse(chinese.exists, "the translation stayed")
        app.terminate()
    }
}
