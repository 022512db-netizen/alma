import XCTest

/// Hold Send, slide up to a quick phrase, let go: it is sent (Discord:
/// Alex). The + sits left of the field and Send stays in the bar while the
/// field is empty. PNGs go to DESIGN_SHOTS_DIR when it is set.
final class QuickPhrasesUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func launch(_ extra: [String: String] = [:]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_DESIGN_IDLE": "1", "ALMA_DEV_DESIGN_TURN": "1",
                                 "ALMA_DEV_NO_SAFE_MODE": "1"].merging(extra) { $1 }
        app.launch()
        return app
    }

    func testHoldSendSlidesToAPhrase() {
        let app = launch()
        let send = app.descendants(matching: .any).matching(identifier: "composerSend").firstMatch
        XCTAssertTrue(send.waitForExistence(timeout: 30), "Send is in the bar with an empty field")
        let attach = app.buttons.matching(NSPredicate(format: "label IN {'Attach', '附件'}")).firstMatch
        XCTAssertTrue(attach.exists)
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        XCTAssertLessThan(attach.frame.midX, field.frame.minX, "+ sits left of the field")
        sleep(1)
        shot("phrases-bar")
        // Up 70pt: past the dead zone, two rows per row moved → the third phrase.
        let start = send.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        start.press(forDuration: 0.7, thenDragTo: start.withOffset(CGVector(dx: -6, dy: -70)))
        XCTAssertTrue(app.staticTexts["提交并推送"].firstMatch.waitForExistence(timeout: 10), "the picked phrase was sent")
        shot("phrases-sent")
    }

    func testArcShot() throws {
        try XCTSkipIf(ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] == nil, "no DESIGN_SHOTS_DIR")
        let app = launch(["ALMA_DEV_PHRASES_OPEN": "2"])
        XCTAssertTrue(app.descendants(matching: .any).matching(identifier: "composerSend").firstMatch.waitForExistence(timeout: 30))
        sleep(2)
        shot("phrases-arc")
    }
}
