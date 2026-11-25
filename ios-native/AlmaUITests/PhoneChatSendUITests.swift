import XCTest
import UIKit

/// Send with the keyboard up, in the pages a phone really sends from: a
/// new chat pushed over the list and a chat opened from it (Discord: Ian,
/// iPhone on iOS 27.0 — Send froze the whole app, the caret still blinking).
/// On an iOS 27.0 iPhone simulator both hung here while a send put the
/// keyboard away; the design page alone (ComposerSendResponsiveUITests)
/// never did.
@MainActor
final class PhoneChatSendUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func launch(_ env: [String: String] = [:]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1"].merging(env) { $1 }
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        return app
    }

    private func shot(_ app: XCUIApplication, _ name: String) {
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    private func input(_ app: XCUIApplication) -> XCUIElement {
        app.textViews.firstMatch.exists ? app.textViews.firstMatch : app.textFields.firstMatch
    }

    /// Type into the composer with the keyboard up and tap Send: the sent
    /// words show and the app keeps answering.
    private func sendFromComposer(_ app: XCUIApplication, _ tag: String) {
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 15), "no composer (\(tag))")
        field.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5), "no keyboard (\(tag))")
        let words = "Send check \(tag) \(Int.random(in: 1000...9999))"
        input(app).typeText(words)
        sleep(1)
        let send = app.buttons.matching(identifier: "composerSend").firstMatch
        XCTAssertTrue(send.waitForExistence(timeout: 5), "no Send (\(tag))")
        shot(app, "\(tag) before send")
        let started = Date()
        send.tap()
        let bubble = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@ AND identifier != 'composerField'", words)).firstMatch
        XCTAssertTrue(bubble.waitForExistence(timeout: 10), "the sent message never showed (\(tag))")
        XCTAssertLessThan(Date().timeIntervalSince(started), 15, "the app hung after Send (\(tag))")
        sleep(2)
        shot(app, "\(tag) after send")
        // iOS 27.0 keeps the keyboard up after a send: putting it away
        // there is what froze the app (ComposerPrefs.sendCanDismiss).
        if UIDevice.current.systemVersion.hasPrefix("27.0") {
            XCTAssertTrue(app.keyboards.firstMatch.exists, "iOS 27.0 put the keyboard away after Send (\(tag))")
        }
        // A main thread that hangs fails here: XCUITest cannot snapshot it.
        input(app).tap()
        XCTAssertLessThan(Date().timeIntervalSince(started), 25, "the app stopped answering after Send (\(tag))")
        XCTAssertEqual(app.state, .runningForeground)
        // And a second message in the same chat.
        if app.keyboards.firstMatch.waitForExistence(timeout: 5) {
            input(app).typeText("again \(tag)")
            sleep(1)
            app.buttons.matching(identifier: "composerSend").firstMatch.tap()
            sleep(2)
            input(app).tap()
            XCTAssertEqual(app.state, .runningForeground)
        }
    }

    func testNewChatFromList() {
        let app = launch()
        let compose = app.buttons.matching(identifier: "threadsNewChat").firstMatch
        XCTAssertTrue(compose.waitForExistence(timeout: 30), "no New Chat button")
        compose.tap()
        sendFromComposer(app, "new")
    }

    func testChatOpenedFromList() {
        let app = launch()
        let row = app.staticTexts["Why is Friday's TestFlight build missing"]
        XCTAssertTrue(row.waitForExistence(timeout: 30), "no chat row")
        row.tap()
        sendFromComposer(app, "open")
    }
}
