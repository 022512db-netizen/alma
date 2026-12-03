import XCTest

/// Chat | Today | Routines answers a touch as Recents | Projects | GTD does:
/// held, its lens slides along with the finger and the page follows where
/// it lets go (Discord: Been). Shots go to DESIGN_SHOTS_DIR when set.
final class PersonalTabSwitchUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testHoldingChatSlidesToRoutinesAndToday() throws {
        for style in ["light", "dark"] {
            let app = XCUIApplication()
            app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-AppleInterfaceStyle", style == "dark" ? "Dark" : "Light"]
            app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_PERSONAL_FILL": "run"]
            app.launch()

            let chat = app.buttons["Chat"].firstMatch
            XCTAssertTrue(chat.waitForExistence(timeout: 30), "the switch never showed")
            sleep(2)
            XCTAssertTrue(chat.isSelected, "opens on Chat")
            shot("personal-switch-\(style)-chat")

            let routines = app.buttons["Routines"].firstMatch
            chat.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
                .press(forDuration: 0.5, thenDragTo: routines.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)))
            sleep(2)
            shot("personal-switch-\(style)-held-to-routines")
            XCTAssertTrue(routines.isSelected, "held Chat and slid to Routines")

            let today = app.buttons["Today"].firstMatch
            routines.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
                .press(forDuration: 0.5, thenDragTo: today.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)))
            sleep(2)
            shot("personal-switch-\(style)-held-to-today")
            XCTAssertTrue(today.isSelected, "held Routines and slid to Today")

            chat.tap()
            sleep(2)
            XCTAssertTrue(chat.isSelected, "a tap goes back to Chat")
            shot("personal-switch-\(style)-tapped-chat")
            app.terminate()
        }
    }

    /// A long press on a message opens its menu while the water a finger
    /// left is still moving, as it does on a still page (Discord: Been,
    /// "对话加入涟漪效果之后，长按…有点失灵"). ALMA_DEV_TOUCH_RIPPLE keeps a
    /// wake running across the page.
    func testLongPressOpensTheMenuWhileTheWaterMoves() throws {
        var opened: [String: Int] = [:]
        for (name, beat) in [("still", ""), ("moving", "0.7")] {
            let app = XCUIApplication()
            app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
            var env = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_PERSONAL_FILL": "run"]
            if !beat.isEmpty { env["ALMA_DEV_TOUCH_RIPPLE"] = beat }
            app.launchEnvironment = env
            app.launch()
            let row = app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'Push it'")).firstMatch
            XCTAssertTrue(row.waitForExistence(timeout: 30), "the conversation never showed")
            sleep(2)
            var n = 0
            for i in 0..<5 {
                row.press(forDuration: 1.0)
                let copy = app.buttons["Copy"].firstMatch
                if copy.waitForExistence(timeout: 3) {
                    n += 1
                    if i == 0 { shot("personal-longpress-\(name)") }
                    app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.08)).tap()
                    _ = copy.waitForNonExistence(timeout: 3)
                } else if i == 0 {
                    shot("personal-longpress-\(name)-missed")
                }
                sleep(1)
            }
            print("LONGPRESS \(name) opened \(n)/5")
            opened[name] = n
            app.terminate()
        }
        XCTAssertEqual(opened["still"], 5, "the menu on a still page")
        XCTAssertEqual(opened["moving"], 5, "the menu while the water moves")
    }
}

