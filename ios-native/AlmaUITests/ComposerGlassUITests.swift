import XCTest

/// The composer as three pieces of glass (iOS 26.1+): +, the field and
/// send. A press on the field swells its glass into its neighbours, as
/// WeChat's does; the press must still be what it was: a tap focuses, a
/// hold talks, long words turn the bar into a card. With DESIGN_SHOTS_DIR
/// the states are written there to look over.
@MainActor
final class ComposerGlassUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func shot(_ name: String) {
        guard let dir else { return }
        try? XCUIScreen.main.screenshot().pngRepresentation
            .write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func launch(_ env: [String: String] = [:]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_DESIGN_IDLE": "1"].merging(env) { $1 }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        return app
    }

    private func pieces(_ app: XCUIApplication) -> (field: XCUIElement, send: XCUIElement) {
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 30), "no composer field")
        let send = app.descendants(matching: .any).matching(identifier: "composerSend").firstMatch
        XCTAssertTrue(send.waitForExistence(timeout: 5), "no Send")
        return (field, send)
    }

    /// A tap on the resting field (the glass swells and parts under it)
    /// still focuses it.
    func testTapFocuses() {
        let app = launch()
        let (field, _) = pieces(app)
        sleep(1)
        shot("glass-rest")
        // A finger's tap: down long enough to see (under the 250ms hold).
        field.press(forDuration: 0.18)
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5), "a tap on the field did not focus it")
        shot("glass-focused")
    }

    /// Long words make the bar a card: the field takes the whole width and
    /// send drops to the row below, tinted.
    func testLongWordsMakeACard() {
        let app = launch()
        let (field, _) = pieces(app)
        field.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5))
        let input = app.textViews.firstMatch.exists ? app.textViews.firstMatch : app.textFields.firstMatch
        // A draft left by an earlier run stays in the design chat.
        if let left = input.value as? String, !left.isEmpty, left != "Message Alma", left != "Hold to talk" {
            input.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: left.count + 2))
        }
        input.typeText("Run the unit tests")
        sleep(1)
        shot("glass-typed")
        let one = pieces(app)
        XCTAssertGreaterThan(one.send.frame.minX, one.field.frame.maxX - 1, "short words wrapped")
        input.typeText(" again, then archive the app for TestFlight and tell me what failed")
        sleep(1)
        shot("glass-card")
        let two = pieces(app)
        XCTAssertGreaterThan(two.send.frame.minY, two.field.frame.maxY - 2, "long words stayed on one line")
        // Leave no draft behind for the next run.
        if let left = input.value as? String {
            input.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: left.count + 2))
        }
    }
}
