import XCTest

/// Several paired computers with herdr: the device menu over the chat list
/// offers All Computers, which opens herdr's merged list, titled so; its
/// title menu picks the computers too (X: @Orz_C). With DESIGN_SHOTS_DIR set,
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
        sleep(1)
        shot("2-device-menu")
        all.tap()
        let title = app.staticTexts["全部电脑"].firstMatch
        XCTAssertTrue(title.waitForExistence(timeout: 10), "herdr's list isn't titled All Computers")
        sleep(2)
        shot("3-herdr-all")
        title.tap()
        XCTAssertTrue(app.buttons["Studio"].firstMatch.waitForExistence(timeout: 5), "herdr's title menu doesn't list the computers")
        sleep(1)
        shot("4-herdr-menu")
        app.buttons["Studio"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["Studio"].firstMatch.waitForExistence(timeout: 10), "picking a computer doesn't title the list with it")
        sleep(2)
        shot("5-herdr-studio")
    }
}
