import XCTest

/// Several paired computers with herdr: the device menu over the chat list
/// offers All Computers, which opens herdr's merged list (X: @Orz_C), and
/// says under each computer whether it is online (Discord: jjb). With DESIGN_SHOTS_DIR set,
/// each step is written there as a PNG.
final class HerdrAllComputersUITests: XCTestCase {
    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testAllComputersFromDeviceMenu() throws {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN", "-home.personal", "NO"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_SPLIT": "1",
                                 "ALMA_DEV_HERDR_PEERS": "Studio", "ALMA_DEV_HERDR_PAIRED": "1"]
        app.launch()
        let device = app.staticTexts["Mac mini"].firstMatch
        XCTAssertTrue(device.waitForExistence(timeout: 30), "the chat list isn't titled with the computer")
        sleep(2)
        shot("1-chats")
        device.tap()
        let all = app.buttons["全部电脑"].firstMatch
        XCTAssertTrue(all.waitForExistence(timeout: 5), "the device menu has no All Computers")
        // Each computer says whether it is online (Discord: jjb).
        let online = app.buttons.allElementsBoundByIndex.contains { $0.label.contains("在线") } || app.staticTexts["在线"].firstMatch.exists
        XCTAssertTrue(online, "the device menu doesn't say which computers are online")
        sleep(1)
        shot("2-device-menu")
        all.tap()
        // herdr's list over the chats is titled with the computer, as the
        // chat list is (c47f91ccb); with All Computers it lists each one's
        // agents, Studio's among them.
        let studio = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Studio")).firstMatch
        XCTAssertTrue(studio.waitForExistence(timeout: 10), "herdr's list doesn't show the other computer's agents")
        sleep(2)
        shot("3-herdr-all")
    }
}
