import XCTest

/// Beside a page (an open Duo held upright; an iPad simulator stands in,
/// ALMA_DEV_DUO) the list has no Alma | herdr | Remote Desktop tabs under
/// its title, which said the side twice (Discord: yetone, "这两块又感觉很冗
/// 余"). The bar's herdr button goes to herdr's list and its Chats button
/// back. Shots go to DESIGN_SHOTS_DIR when it is set.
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
        // A Duo may open with the list already beside the page.
        if show.waitForExistence(timeout: 20) {
            sleep(1)
            show.tap()
            sleep(1)
        }

        func shown(_ label: String) -> XCUIElement? {
            app.buttons.matching(NSPredicate(format: "label == %@", label)).allElementsBoundByIndex.first { $0.isHittable }
        }
        let herdr = try XCTUnwrap({ () -> XCUIElement? in
            for _ in 0..<10 { if let b = shown("Agents") { return b }; sleep(1) }
            return nil
        }(), "no herdr button in the list's bar")
        XCTAssertFalse(app.descendants(matching: .any)["sidebarSideSwitch"].exists, "tabs under the list's title")
        shot(app, "split-sides-chats")

        herdr.tap()
        let chats = app.buttons["Chats"].firstMatch
        XCTAssertTrue(chats.waitForExistence(timeout: 10), "herdr's list didn't come in")
        sleep(1)
        XCTAssertFalse(app.descendants(matching: .any)["sidebarSideSwitch"].exists, "tabs under herdr's title")
        shot(app, "split-sides-herdr")

        chats.tap()
        sleep(2)
        XCTAssertNotNil(shown("Agents"), "the chats didn't come back")
        XCTAssertFalse(chats.isHittable, "herdr's list is still on show")
        shot(app, "split-side-switch-back")
    }
}
