import XCTest

/// Switching the model of a Codex chat keeps the chat on screen: picking
/// one flipped it to the terminal (X: @Tomyu_2034). A bare `/model` opens
/// Alma's list, and a model Codex refuses is said and taken back.
@MainActor
final class HerdrCodexModelUITests: XCTestCase {
    private var app: XCUIApplication!

    private func save(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private var picker: XCUIElement { app.buttons["agentPicker"].firstMatch }

    private func shows(_ model: String, _ what: String) {
        let there = XCTNSPredicateExpectation(predicate: NSPredicate(format: "label CONTAINS %@", model), object: picker)
        XCTAssertEqual(XCTWaiter.wait(for: [there], timeout: 8), .completed, "\(what): the button says \(picker.exists ? picker.label : "nothing")")
        XCTAssertTrue(app.textViews.firstMatch.exists, "\(what): the chat gave way to the terminal")
    }

    /// Opens the button's menu and picks `model`.
    private func pick(_ model: String) {
        picker.tap()
        let row = app.buttons[model].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 5), "no \(model) in the menu")
        row.tap()
    }

    func testPickingAModelStaysInTheChat() {
        app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_HERDR_OPEN": "p5", "ALMA_DEV_HERDR_CODEX": "1"]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(picker.waitForExistence(timeout: 30), "no model button")
        shows("GPT-6 Sol", "at first")

        pick("GPT-5.5")
        shows("GPT-5.5", "picked")
        sleep(3)
        shows("GPT-5.5", "a while later")
        save("codex-1-picked")

        // Codex doesn't have this one: its words, and the model it stays on.
        pick("GPT Gone")
        let refusal = app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'is unavailable'")).firstMatch
        XCTAssertTrue(refusal.waitForExistence(timeout: 8), "the refusal isn't said")
        shows("GPT-5.5", "refused")
        save("codex-2-refused")

        let input = app.textViews.firstMatch
        input.tap()
        input.typeText("/model")
        save("codex-3-typed")
        app.descendants(matching: .any).matching(NSPredicate(format: "identifier == 'composerSend' OR label == 'Send'")).firstMatch.tap()
        let row = app.buttons.matching(NSPredicate(format: "label CONTAINS 'GPT-6 Sol'")).firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 5), "a bare /model didn't open the list")
        sleep(1)
        save("codex-4-list")
        row.tap()
        shows("GPT-6 Sol", "picked from the list")
        save("codex-5-back")
    }
}
