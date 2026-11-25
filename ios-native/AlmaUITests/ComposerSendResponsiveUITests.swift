import XCTest
import UIKit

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
            // Never on iOS 27.0, where that froze the app (Discord: Ian).
            if dismisses, round == 0 {
                if UIDevice.current.systemVersion.hasPrefix("27.0") {
                    XCTAssertTrue(app.keyboards.firstMatch.exists, "iOS 27.0 put the keyboard away after Send")
                } else {
                    XCTAssertFalse(app.keyboards.firstMatch.exists, "the keyboard stayed up after Send")
                }
            }
            // A main thread that hangs fails here: XCUITest cannot get a
            // snapshot of an app that does not answer.
            input(app).tap()
            XCTAssertLessThan(Date().timeIntervalSince(started), 20, "the app hung after Send (round \(round))")
            XCTAssertEqual(app.state, .runningForeground)
            add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        }
    }

    /// The keyboard up, Send: the sent words show as a bubble and the page
    /// answers (Discord: Ian, iOS 27.0 — the Mac got the message, the
    /// phone never drew it and froze).
    func testDesignChatSendShowsBubble() { sendShowsBubble([:]) }

    /// The same with a reply that starts and streams (a turn), under a
    /// long conversation: the thinking row, the turn's capsules and the
    /// Stop button all come in with the bubble.
    func testDesignChatSendShowsBubbleWithTurn() {
        sendShowsBubble(["ALMA_DEV_DESIGN_TURN": "1", "ALMA_DEV_DESIGN_LONG": "80"], long: true)
    }

    /// Pinyin, with the words still being composed (marked) when Send is
    /// tapped, and with them committed first.
    func testDesignChatSendPinyinComposing() { sendShowsBubble(["ALMA_DEV_DESIGN_TURN": "1"], pinyin: .composing) }
    func testDesignChatSendPinyinCommitted() { sendShowsBubble(["ALMA_DEV_DESIGN_TURN": "1"], pinyin: .committed) }

    enum Pinyin { case composing, committed }

    private func sendShowsBubble(_ env: [String: String], long: Bool = false, pinyin: Pinyin? = nil) {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN": "design", "ALMA_DEV_DESIGN_IDLE": "1"].merging(env) { $1 }
        if pinyin != nil {
            app.launchArguments += ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN",
                                    "-AppleKeyboards", "(zh_Hans-Pinyin@sw=Pinyin;hw=Automatic)", "-AppleKeyboardsExpanded", "1"]
        } else {
            app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        }
        app.launch()
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 30), "no field")
        field.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5), "no keyboard")
        if let pinyin {
            input(app).typeText("nihao")
            sleep(1)
            shot(app, "pinyin typed")
            if pinyin == .committed {
                let space = app.keyboards.buttons.matching(NSPredicate(format: "label IN {'space', '空格', '选定'}")).firstMatch
                if space.exists { space.tap() } else { app.keyboards.firstMatch.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.9)).tap() }
                sleep(1)
            }
            let send = app.buttons.matching(identifier: "composerSend").firstMatch
            XCTAssertTrue(send.waitForExistence(timeout: 5), "no Send")
            shot(app, "before send")
            let started = Date()
            send.tap()
            sleep(3)
            shot(app, "after send")
            input(app).tap()
            XCTAssertLessThan(Date().timeIntervalSince(started), 25, "the app stopped answering after Send")
            XCTAssertEqual(app.state, .runningForeground)
            return
        }
        let words = long
            ? "Bubble check \(Int.random(in: 1000...9999)): look at why the archive fails again and tell me which step of the workflow breaks first"
            : "Bubble check \(Int.random(in: 1000...9999))"
        input(app).typeText(words)
        sleep(1)
        let send = app.buttons.matching(identifier: "composerSend").firstMatch
        XCTAssertTrue(send.waitForExistence(timeout: 5), "no Send")
        shot(app, "before send")
        let started = Date()
        send.tap()
        let bubble = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@ AND identifier != 'composerField'", String(words.prefix(17)))).firstMatch
        XCTAssertTrue(bubble.waitForExistence(timeout: 10), "the sent message never showed")
        XCTAssertLessThan(Date().timeIntervalSince(started), 15, "the app hung after Send")
        shot(app, "after send")
        input(app).tap()
        XCTAssertLessThan(Date().timeIntervalSince(started), 25, "the app stopped answering after Send")
        XCTAssertEqual(app.state, .runningForeground)
    }

    private func shot(_ app: XCUIApplication, _ name: String) {
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    func testDesignChatSend() { sendTwice(launch(["ALMA_DEV_SCREEN": "design", "ALMA_DEV_DESIGN_IDLE": "1"]), dismisses: true) }
    func testHerdrChatSend() { sendTwice(launch(["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_HERDR_OPEN": "p1"])) }
}
