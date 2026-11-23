import XCTest

/// An agent's chat,
/// against the stand-in Mac, written as PNGs to DESIGN_SHOTS_DIR. Skipped
/// without it.
final class HerdrChatDesignShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    private func open(_ after: Bool, _ env: [String: String], wait: String) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        var e = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1"]
        if after { e["ALMA_DEV_HERDR_DESIGN"] = "after" }
        app.launchEnvironment = e.merging(env) { $1 }
        app.launch()
        XCTAssertTrue(app.staticTexts[wait].firstMatch.waitForExistence(timeout: 30))
        sleep(3)
        return app
    }

    private func type(_ app: XCUIApplication, _ text: String) {
        let field = app.textViews.firstMatch
        field.tap()
        sleep(1)
        field.typeText(text)
        sleep(1)
    }

    /// Files the agent sent with `alma send`: a card for the PDF, the
    /// picture, and the PDF opened; a card for one gone since says so.
    func testSentFilesShots() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        let app = open(true, ["ALMA_DEV_HERDR_OPEN": "p3", "ALMA_DEV_HERDR_SENT": "1"], wait: "Sent you the release notes as a PDF, and the downloads chart.")
        shot("8-sent-files")
        let pdf = app.buttons["Release notes 0.4.670.pdf"].firstMatch
        XCTAssertTrue(pdf.waitForExistence(timeout: 10))
        pdf.tap()
        sleep(3)
        shot("9-sent-pdf-open")
        app.buttons.matching(NSPredicate(format: "label IN {'Done', '完成'}")).firstMatch.tap()
        sleep(2)
        app.swipeDown()
        sleep(2)
        let gone = app.buttons["Alma-0.4.669.zip"].firstMatch
        if gone.waitForExistence(timeout: 10) {
            gone.tap()
            sleep(2)
            shot("10-sent-gone")
        } else {
            XCTFail("no card for the gone build")
        }
        app.terminate()
    }

    func testShots() throws {
        try XCTSkipIf(dir == nil, "no DESIGN_SHOTS_DIR")
        for after in [true] {
            let tag = after ? "after" : "now"
            var app = open(after, ["ALMA_DEV_HERDR_OPEN": "p4"], wait: "Find why it flakes and fix it.")
            shot("1-working-\(tag)")
            app.buttons.matching(NSPredicate(format: "label IN {'Stop', '停止'}")).firstMatch.tap()
            sleep(1)
            shot("3-stopping-\(tag)")
            app.terminate()

            if after {
                app = open(after, ["ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_PLAN_OPEN": "1"], wait: "Find why it flakes and fix it.")
                shot("2-plan-\(tag)")
                app.terminate()
            }

            app = open(after, ["ALMA_DEV_HERDR_OPEN": "p1", "ALMA_DEV_HERDR_APPROVAL": "edit"], wait: "The archive fails on CI since the deployment target went to 17. Find out why and fix it.")
            sleep(2)
            shot("4-edit-approval-\(tag)")
            app.terminate()

            app = open(after, ["ALMA_DEV_HERDR_OPEN": "p3"], wait: "The archive fails on CI since the deployment target went to 17. Find out why and fix it.")
            type(app, "/")
            shot("5-slash-\(tag)")
            type(app, "re")
            shot("6-slash-typed-\(tag)")
            app.terminate()

            app = open(after, ["ALMA_DEV_HERDR_OPEN": "p6", "ALMA_DEV_HERDR_LINK": "reconnecting", "ALMA_DEV_HERDR_KEEP_CHAT": "1"],
                       wait: "The archive fails on CI since the deployment target went to 17. Find out why and fix it.")
            type(app, "Try the arm64 slice too")
            shot("7-reconnecting-\(tag)")
            app.terminate()
        }
    }
}
