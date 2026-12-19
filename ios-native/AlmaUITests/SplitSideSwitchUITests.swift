import XCTest

/// Beside a page the list is topped by the phone's side switch, Alma |
/// herdr | Remote Desktop, and so is herdr's list: an open Duo held upright
/// slides its list in over the page with a bar that drew no buttons, so
/// the Agents button up there had been no way in (Discord: yetone, "为什么
/// 没有 herdr 入口？"). An iPad simulator held upright stands in for the
/// Duo (ALMA_DEV_DUO). Shots go to DESIGN_SHOTS_DIR when it is set.
final class SplitSideSwitchUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ app: XCUIApplication, _ name: String) {
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testHerdrFromTheSlidInList() throws {
        XCUIDevice.shared.orientation = .portrait
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN": "board", "ALMA_DEV_BOARD_REAL": "1", "ALMA_DEV_BOARD_HOME": "chats",
            "ALMA_DEV_DUO": "1", "ALMA_DEV_NO_SAFE_MODE": "1",
        ]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", "dark"]
        app.launch()
        let show = app.buttons["Show Sidebar"].firstMatch
        XCTAssertTrue(show.waitForExistence(timeout: 30), "no sidebar button on the page")
        sleep(1)
        show.tap()
        sleep(1)

        XCTAssertTrue(app.buttons["side.herdr"].firstMatch.waitForExistence(timeout: 10), "no herdr in the list's side switch")
        sleep(1)
        // Both lists stay alive, each with its switch: the one on show.
        func shown(_ id: String) -> XCUIElement? {
            app.buttons.matching(identifier: id).allElementsBoundByIndex.first { $0.isHittable }
        }
        let herdr = try XCTUnwrap(shown("side.herdr"), "herdr can't be tapped in the list")
        XCTAssertTrue(try XCTUnwrap(shown("side.alma")).isSelected, "the chats' switch doesn't show Alma picked")
        XCTAssertLessThan(herdr.frame.midX, app.windows.firstMatch.frame.midX, "the switch isn't in the list: \(herdr.frame)")
        shot(app, "split-side-switch-chats")

        herdr.tap()
        // herdr's list, topped by the same switch with herdr picked.
        let chats = app.buttons["Chats"].firstMatch
        XCTAssertTrue(chats.waitForExistence(timeout: 10), "herdr's list didn't come in")
        sleep(1)
        XCTAssertTrue(try XCTUnwrap(shown("side.herdr"), "herdr's list has no switch").isSelected, "herdr's switch doesn't show herdr picked")
        sleep(1)
        shot(app, "split-side-switch-herdr")

        try XCTUnwrap(shown("side.alma"), "no Alma in herdr's switch").tap()
        sleep(2)
        XCTAssertTrue(try XCTUnwrap(shown("side.alma"), "the chats didn't come back").isSelected, "the chats didn't come back")
        XCTAssertFalse(chats.isHittable, "herdr's list is still on show")
        shot(app, "split-side-switch-back")
    }
}
