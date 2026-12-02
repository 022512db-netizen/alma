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

/// A workspace HTML page opens in the computer's Alma browser, like the
/// desktop's "Open in built-in browser" (Discord: EC). Needs a real server:
/// WS_BROWSER_BASE (its address) and WS_BROWSER_THREAD (a chat whose
/// workspace holds index.html), passed as TEST_RUNNER_ variables.
@MainActor
final class WorkspaceOpenInBrowserUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    func testHTMLFileOpensInComputerBrowser() throws {
        let env = ProcessInfo.processInfo.environment
        guard let base = env["WS_BROWSER_BASE"], let title = env["WS_BROWSER_THREAD"] else {
            throw XCTSkip("WS_BROWSER_BASE / WS_BROWSER_THREAD not set")
        }
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_BASE_URL": base, "ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        for label in ["Allow", "Don’t Allow", "Don't Allow"] {
            let b = XCUIApplication(bundleIdentifier: "com.apple.springboard").alerts.buttons[label].firstMatch
            if b.waitForExistence(timeout: 3) { b.tap(); break }
        }
        func shot(_ name: String) {
            let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
            a.name = name
            a.lifetime = .keepAlways
            add(a)
        }
        let row = app.staticTexts[title].firstMatch
        // A fresh install may open on Agents: go back to the chat list.
        if !row.waitForExistence(timeout: 10) {
            let back = app.navigationBars.buttons.element(boundBy: 0)
            if back.exists { back.tap() }
        }
        XCTAssertTrue(row.waitForExistence(timeout: 20), "the chat is not listed")
        row.tap()
        let folder = app.buttons["Workspace"].firstMatch
        XCTAssertTrue(folder.waitForExistence(timeout: 15), "no Workspace button")
        folder.tap()
        let file = app.staticTexts["index.html"].firstMatch
        XCTAssertTrue(file.waitForExistence(timeout: 15), "index.html not in Files")
        file.tap()
        let open = app.buttons["filePreview.openInBrowser"].firstMatch
        XCTAssertTrue(open.waitForExistence(timeout: 15), "no Open in built-in browser")
        shot("1-preview")
        open.tap()
        let browser = app.buttons["Browser"].firstMatch
        XCTAssertTrue(browser.waitForExistence(timeout: 10))
        let onBrowser = NSPredicate(format: "isSelected == true")
        expectation(for: onBrowser, evaluatedWith: browser)
        waitForExpectations(timeout: 15)
        // The computer's browser was sent the served page: its host shows.
        XCTAssertTrue(app.staticTexts["localhost"].firstMatch.waitForExistence(timeout: 15), "the address never reached the browser")
        shot("2-browser")
    }
}

/// Another computer picked in Settings: Settings stays open on it rather
/// than closing onto the chat list (Discord: Been). Two pairings to one
/// real server (WS_BROWSER_BASE, by 127.0.0.1 and by localhost).
@MainActor
final class SettingsSwitchStaysUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    func testSwitchingDeviceKeepsSettingsOpen() throws {
        guard let base = ProcessInfo.processInfo.environment["WS_BROWSER_BASE"], let port = URL(string: base)?.port else {
            throw XCTSkip("WS_BROWSER_BASE not set")
        }
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        for label in ["Allow", "Don’t Allow", "Don't Allow"] {
            let b = XCUIApplication(bundleIdentifier: "com.apple.springboard").alerts.buttons[label].firstMatch
            if b.waitForExistence(timeout: 3) { b.tap(); break }
        }
        func shot(_ name: String) {
            let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
            a.name = name
            a.lifetime = .keepAlways
            add(a)
        }
        // A fresh install asks for notifications once paired: answer it.
        let springboard = XCUIApplication(bundleIdentifier: "com.apple.springboard")
        func answerSystemPrompt() {
            for label in ["Allow", "Don’t Allow", "Don't Allow"] {
                let b = springboard.alerts.buttons[label].firstMatch
                if b.waitForExistence(timeout: 2) { b.tap(); return }
            }
        }
        for host in ["127.0.0.1", "localhost"] {
            app.open(URL(string: "alma://connect?u=http://\(host):\(port)")!)
            let connect = app.alerts.buttons["Connect"].firstMatch
            if !connect.waitForExistence(timeout: 15) { shot("no-alert-\(host)") }
            XCTAssertTrue(connect.exists, "no pairing alert for \(host)")
            connect.tap()
            answerSystemPrompt()
            shot("paired-\(host)")
        }
        let settings = app.buttons["Settings"].firstMatch
        XCTAssertTrue(settings.waitForExistence(timeout: 20), "no Settings button")
        settings.tap()
        let rows = app.buttons.matching(identifier: "settings.device")
        XCTAssertTrue(rows.element(boundBy: 1).waitForExistence(timeout: 10), "two devices are not listed")
        let other = rows.element(boundBy: 0).isSelected ? rows.element(boundBy: 1) : rows.element(boundBy: 0)
        XCTAssertFalse(other.isSelected)
        shot("1-before")
        other.tap()
        // The pick takes, and Settings is still on screen over it.
        expectation(for: NSPredicate(format: "isSelected == true"), evaluatedWith: other)
        waitForExpectations(timeout: 10)
        let done = app.buttons["Done"].firstMatch
        XCTAssertTrue(done.waitForExistence(timeout: 2))
        Thread.sleep(forTimeInterval: 1.5)
        XCTAssertTrue(done.exists, "Settings closed after the switch")
        XCTAssertTrue(other.isSelected)
        shot("2-after")
    }
}
