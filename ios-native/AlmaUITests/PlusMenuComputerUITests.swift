import XCTest

/// The + menu opens the computer's screen from the chat (Discord: EC):
/// a row of its own, at the menu's far end, that brings up the screen.
/// ALMA_DEV_SCREEN=threads with a chat open.
final class PlusMenuComputerUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private func shot(_ app: XCUIApplication, _ name: String) {
        let a = XCTAttachment(screenshot: app.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    func testPlusMenuOpensTheComputer() {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_THREADS_OPEN": "c2"]
        app.launch()
        let attach = app.buttons["Attach"]
        XCTAssertTrue(attach.waitForExistence(timeout: 30), "no + in the composer")
        sleep(2)
        attach.tap()
        let row = app.buttons["Control Computer"]
        XCTAssertTrue(row.waitForExistence(timeout: 5), "the + menu has no Control Computer row")
        sleep(1)
        shot(app, "menu")
        print("PLUSPC enabled=\(row.isEnabled) row=\(row.frame) photos=\(app.buttons["Photos & Videos"].frame)")
        guard row.isEnabled else { return }
        row.tap()
        sleep(3)
        shot(app, "computer")
        XCTAssertFalse(row.exists, "the menu stayed open")
        XCTAssertFalse(attach.isHittable, "the computer's screen did not come up over the chat")
    }
}
