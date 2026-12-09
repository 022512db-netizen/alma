import XCTest

/// A pane's screen with the keyboard put away leaves one button to bring it
/// back. On an iPhone Duo the bar stands down the window's right edge, and
/// the button stood just left of it, alone over the screen's last lines
/// (reported by the user): it belongs in the rail's column, under the rail's
/// own buttons.
final class HerdrScreenKeyboardRailUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testKeyboardButtonStandsInTheRail() throws {
        try check(fromChat: false)
    }

    /// The way it was seen on the phone: the pane opens on its chat and the
    /// screen is switched to. The screen blurs in, scaled, and the rail's
    /// reading taken then said there was none.
    func testKeyboardButtonStandsInTheRailAfterTheChat() throws {
        try check(fromChat: true)
    }

    private func check(fromChat: Bool) throws {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        var env = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p3"]
        if !fromChat { env["ALMA_DEV_HERDR_MODE"] = "screen" }
        app.launchEnvironment = env
        app.launch()
        let window = app.windows.firstMatch.frame
        // The Duo's inner screen: wider than any phone's portrait window.
        try XCTSkipUnless(window.width > 440, "an iPhone Duo's rail")

        if fromChat {
            let toScreen = app.buttons["Show screen"].firstMatch
            XCTAssertTrue(toScreen.waitForExistence(timeout: 30), "no switch to the screen")
            toScreen.tap()
        }
        let hide = app.buttons["Hide keyboard"].firstMatch
        XCTAssertTrue(hide.waitForExistence(timeout: 30), "the keyboard never came up")
        sleep(1)
        hide.tap()
        let show = app.buttons["Show keyboard"].firstMatch
        XCTAssertTrue(show.waitForExistence(timeout: 10), "no button to bring the keyboard back")
        sleep(2)
        shot(fromChat ? "screen-keyboard-rail-from-chat" : "screen-keyboard-rail")

        // The rail's buttons: right of the page, above the keyboard button.
        let rail = app.buttons.allElementsBoundByIndex
            .filter { $0.exists && $0.frame.width > 0 && $0.frame.minX > window.width * 0.7 && $0.frame.maxY < show.frame.minY }
            .map { $0.frame.midX }
        print("RAILCHECK window=\(window) show=\(show.frame) rail=\(rail)")
        try XCTSkipIf(rail.isEmpty, "no rail on this device")
        let column = rail.sorted()[rail.count / 2]
        XCTAssertEqual(show.frame.midX, column, accuracy: 3, "the keyboard button stands in the rail's column")
        // And at the rail's buttons' size: 44 pt meant the page had decided
        // there was no rail (seen after the switch from the chat).
        XCTAssertEqual(show.frame.width, 48, accuracy: 1, "the keyboard button is the rail's size")
    }
}
