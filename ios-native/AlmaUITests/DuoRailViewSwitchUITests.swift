import XCTest

/// The switch between an agent's chat and its terminal stands in iPhone
/// Duo's rail however short the rail is. The system folds a rail's buttons
/// into its own "…" to keep the tab bar at the foot whole, from the end up:
/// with the keyboard up, or two Live Activities in the island above, the
/// switch was the first to go and the terminal looked unreachable
/// (yetone: "为啥无法切换到 TUI 界面了"). Run on an iPhone Duo simulator;
/// shots go to DESIGN_SHOTS_DIR.
final class DuoRailViewSwitchUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func rail(_ app: XCUIApplication, _ name: String) -> [XCUIElement] {
        let window = app.windows.firstMatch.frame
        let found = app.buttons.allElementsBoundByIndex.filter {
            $0.exists && $0.frame.width > 10 && $0.frame.minX >= window.maxX - 90 && $0.frame.maxX <= window.maxX + 1 && $0.frame.minY > 0
        }
        print("DUOSWITCHER \(name) window=\(window) rail=\(found.map { "\($0.label)@\(Int($0.frame.minY))-\(Int($0.frame.maxY))" })")
        return found
    }

    private func check(_ app: XCUIApplication, _ name: String, has label: String) -> XCUIElement? {
        sleep(2)
        shot("duo-switch-\(name)")
        let buttons = rail(app, name)
        let found = buttons.first { $0.label == label }
        XCTAssertNotNil(found, "\(name): \"\(label)\" isn't in the rail")
        XCTAssertEqual(buttons.filter { $0.label == "More" }.count, 1, "\(name): one … in the rail")
        return found
    }

    func testViewSwitchStaysInTheRail() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p3"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", "dark", "-chat.water", "NO"]
        app.launch()
        let field = app.textViews.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 40), "no composer")
        sleep(2)
        try XCTSkipIf(rail(app, "start").isEmpty, "an iPhone Duo's rail")
        _ = check(app, "chat", has: "Show screen")

        // The keyboard takes the rail's lower half.
        field.tap()
        _ = app.keyboards.firstMatch.waitForExistence(timeout: 5)
        let toScreen = check(app, "keyboard", has: "Show screen")

        // The one "…" holds More's own rows and what the rail left out.
        if let more = rail(app, "more").first(where: { $0.label == "More" }) {
            more.tap()
            sleep(1)
            shot("duo-switch-more")
            print("DUOSWITCHER menu=\(app.buttons.allElementsBoundByIndex.filter { $0.exists }.map { $0.label })")
            XCTAssertTrue(app.buttons["Hand Off…"].exists, "More's own rows aren't one tap away")
            XCTAssertTrue(app.buttons["Find in Chat"].exists, "Find is nowhere")
            app.windows.firstMatch.coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.2)).tap()
            sleep(1)
        }

        toScreen?.tap()
        // The terminal comes up with the keyboard.
        check(app, "screen", has: "Show chat")?.tap()
        XCTAssertTrue(app.buttons["Show screen"].firstMatch.waitForExistence(timeout: 10), "not back on the chat")

        // Apps still opens its grid from the rail.
        let apps = app.buttons["Apps"].firstMatch
        if apps.waitForExistence(timeout: 3), apps.isHittable {
            apps.tap()
            sleep(1)
            shot("duo-switch-apps")
            XCTAssertTrue(app.buttons["Git"].firstMatch.exists, "the apps grid didn't open")
        }
    }
}
