import XCTest

/// A ```text block of long Chinese paragraphs, at the end of a reply. Unwrapped,
/// a paragraph was one line wider than a GPU texture, and the whole block drew
/// blank under its "text" header (Discord: Been). It must wrap to the box.
/// With DESIGN_SHOTS_DIR set, a screenshot of it goes there.
final class CodeBlockWrapUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    func testTextBlockWrapsToTheBox() throws {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_THREADS_OPEN": "c2", "ALMA_DEV_THREADS_CODE": "text"]
        app.launch()
        let para = app.staticTexts.matching(NSPredicate(format: "label CONTAINS '第3段'")).firstMatch
        XCTAssertTrue(para.waitForExistence(timeout: 20), "the text block is not there")
        for _ in 0..<6 where !para.isHittable { app.swipeUp(); sleep(1) }
        sleep(2)
        let window = app.windows.firstMatch.frame
        print("CODEBLOCK para \(para.frame) window \(window)")
        if let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            let suffix = ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? ""
            try? XCUIScreen.main.screenshot().pngRepresentation
                .write(to: URL(fileURLWithPath: dir).appendingPathComponent("codeblock-text\(suffix).png"))
        }
        XCTAssertLessThanOrEqual(para.frame.width, window.width, "the paragraph runs off as one line")
    }
}
