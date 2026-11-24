import XCTest

/// Send in a conversation leaves the app answering: the field takes the
/// next words and the page still scrolls (Discord: Ian — after Send the
/// whole app froze with the caret still blinking).
@MainActor
final class ComposerSendResponsiveUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func launch(_ env: [String: String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_NO_SAFE_MODE": "1"].merging(env) { $1 }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        return app
    }

    private func input(_ app: XCUIApplication) -> XCUIElement {
        app.textViews.firstMatch.exists ? app.textViews.firstMatch : app.textFields.firstMatch
    }

    private func sendTwice(_ app: XCUIApplication, dismisses: Bool = false) {
        let deadline = Date().addingTimeInterval(30)
        while !app.textViews.firstMatch.exists, !app.textFields.firstMatch.exists, Date() < deadline { sleep(1) }
        let composer = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        if composer.exists { composer.tap() }
        sleep(2)
        for round in 0..<2 {
            let field = input(app)
            XCTAssertTrue(field.waitForExistence(timeout: 5), "no field (round \(round))")
            field.tap()
            XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5), "no keyboard (round \(round))")
            field.typeText("Run the unit tests again \(round)")
            sleep(1)
            let send = app.buttons.matching(NSPredicate(format: "identifier == 'composerSend' OR label IN {'Send', '发送'}")).firstMatch
            XCTAssertTrue(send.waitForExistence(timeout: 5), "no Send")
            add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
            let started = Date()
            send.tap()
            sleep(2)
            // In Alma's chat the first Send puts the on-screen keyboard away
            // (the step that froze 27.0), so the hang check below covers it.
            if dismisses, round == 0 { XCTAssertFalse(app.keyboards.firstMatch.exists, "the keyboard stayed up after Send") }
            // A main thread that hangs fails here: XCUITest cannot get a
            // snapshot of an app that does not answer.
            input(app).tap()
            XCTAssertLessThan(Date().timeIntervalSince(started), 20, "the app hung after Send (round \(round))")
            XCTAssertEqual(app.state, .runningForeground)
            add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        }
    }

    func testDesignChatSend() { sendTwice(launch(["ALMA_DEV_SCREEN": "design", "ALMA_DEV_DESIGN_IDLE": "1"]), dismisses: true) }
    func testHerdrChatSend() { sendTwice(launch(["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_HERDR_OPEN": "p1"])) }
}
