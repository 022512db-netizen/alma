import XCTest

/// Antigravity refused the turn and said why only on its screen: the chat
/// shows that reason under the message sent, not just the message.
final class HerdrAgyFailureUITests: XCTestCase {
    func testTheScreensReasonShowsInTheChat() throws {
        let env = ProcessInfo.processInfo.environment
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p9", "ALMA_DEV_HERDR_AGY": "1"]
        app.launch()
        XCTAssertTrue(app.staticTexts["测试一下"].firstMatch.waitForExistence(timeout: 30), "the message sent isn't shown")
        let reason = app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'This service has been disabled'")).firstMatch
        XCTAssertTrue(reason.waitForExistence(timeout: 15), "the screen's reason isn't in the chat")
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label CONTAINS '19fb867c-c336-456b-b6cd-69ba8552f134-1'")).firstMatch.exists, "no error ID")
        if let dir = env["DESIGN_SHOTS_DIR"] {
            sleep(1)
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("agy-failure\(env["DESIGN_SHOTS_SUFFIX"] ?? "").png"))
        }
    }
}
