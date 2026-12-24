import XCTest

/// herdr's list beside the chats on a phone (Alma | herdr): scrolled down
/// and back up to the top, the list is where it started, the workspace bar
/// over the chats again (Discord: tuantuantrader, "上滑后再下滑回到顶部，
/// 不展示工作区 回不到最顶部"). Shots go to DESIGN_SHOTS_DIR.
final class HerdrListTopUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func chip(_ app: XCUIApplication) -> XCUIElement {
        app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'website'")).firstMatch
    }

    private func roundTrip(_ app: XCUIApplication, _ name: String, up: Int, down: Int) {
        let bar = chip(app)
        XCTAssertTrue(bar.waitForExistence(timeout: 30), "no workspace bar")
        sleep(2)
        let y0 = bar.frame.minY
        shot("\(name)-0-top")
        // The list on screen: beside it, off to the left, are the chats.
        let list = app.collectionViews.allElementsBoundByIndex.first { $0.frame.minX >= 0 && $0.frame.width > 0 }
            ?? app.collectionViews.firstMatch
        for _ in 0..<up { list.swipeUp(velocity: .fast) }
        sleep(1)
        shot("\(name)-1-down")
        for _ in 0..<down { list.swipeDown(velocity: .fast) }
        sleep(3)
        shot("\(name)-2-back")
        print("LISTTOP \(name) y0=\(y0) y1=\(bar.exists ? bar.frame.minY : -1) hittable=\(bar.exists && bar.isHittable)")
        XCTAssertTrue(bar.exists && bar.isHittable, "\(name): the workspace bar didn't come back")
        // A swipe down at the top is a pull, and shows the search field:
        // the list then makes room for it, the workspaces just under it.
        // With no field, the list is back where it started. The field must
        // never come to rest over the workspaces (Discord: tuantuantrader).
        let search = app.descendants(matching: .any).matching(identifier: "herdrSearch").firstMatch
        let shown = search.exists && search.frame.height > 0
        print("LISTTOP \(name) search=\(shown ? search.frame.debugDescription : "none")")
        if shown {
            XCTAssertLessThanOrEqual(search.frame.maxY, bar.frame.minY + 1, "\(name): the search field came over the workspaces")
            XCTAssertLessThanOrEqual(bar.frame.minY, y0 + 60, "\(name): the list stopped short of its top")
        } else {
            XCTAssertEqual(bar.frame.minY, y0, accuracy: 2, "\(name): the list stopped short of its top")
        }
    }

    func testPhoneHerdrSideComesBackToTop() throws {
        XCUIDevice.shared.orientation = .portrait
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN": "board", "ALMA_DEV_BOARD_REAL": "1", "ALMA_DEV_BOARD_HOME": "chats",
            "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_MANY": "1",
        ]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        let side = app.tabBars.buttons["herdr"].firstMatch, chats = app.buttons["Chats and search"].firstMatch
        // It opens on Alma's home or on the list, as the test before left it
        // set; the tabs are at the list's foot only.
        if !side.waitForExistence(timeout: 5), chats.waitForExistence(timeout: 25) { chats.tap() }
        XCTAssertTrue(side.waitForExistence(timeout: 30), "no Alma | herdr switch")
        sleep(2)
        side.tap()
        roundTrip(app, "side-a", up: 3, down: 6)
        roundTrip(app, "side-b", up: 1, down: 2)
    }

    func testStandaloneComesBackToTop() throws {
        XCUIDevice.shared.orientation = .portrait
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_MANY": "1"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        roundTrip(app, "alone", up: 3, down: 6)
    }
}
