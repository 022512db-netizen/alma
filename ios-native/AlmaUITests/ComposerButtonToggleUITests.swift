import XCTest

/// A composer button that opens a menu closes it on a second tap of the
/// same button, as on the desktop (X: @iamforu_): +, More and the effort
/// level, in a conversation's tools row. The second tap goes where the
/// button is, as a finger would: a menu that grew over the button took it
/// as a pick of its lowest row (+ opened the photo picker). Each button
/// gets a fresh launch, so one that misfires cannot hide the next.
/// ALMA_DEV_SCREEN=threads with a chat open and models (ALMA_DEV_CONTEXT).
final class ComposerButtonToggleUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func launch() -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_THREADS_OPEN": "c2", "ALMA_DEV_CONTEXT": "40"]
        app.launch()
        XCTAssertTrue(app.buttons["Attach"].waitForExistence(timeout: 30))
        sleep(2)
        return app
    }

    private func shot(_ app: XCUIApplication, _ name: String) {
        let a = XCTAttachment(screenshot: app.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    private func toggle(_ id: String, row: String, _ name: String) {
        let app = launch()
        let button = app.buttons[id]
        XCTAssertTrue(button.waitForExistence(timeout: 30), "\(name): no button")
        let f = button.frame
        let before = button.label
        let at = app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: f.midX, dy: f.midY))
        at.tap()
        let item = app.buttons[row]
        XCTAssertTrue(item.waitForExistence(timeout: 5), "\(name): the menu did not open")
        sleep(1)
        print("PROBE \(name) button=\(f) row=\(item.frame)")
        shot(app, "\(name)-open")
        at.tap()
        sleep(2)
        shot(app, "\(name)-second-tap")
        print("TOGGLE \(name) stillOpen=\(item.exists) buttonHittable=\(button.isHittable)")
        XCTAssertFalse(item.exists, "\(name): a second tap on the button left its menu open (or opened it again)")
        XCTAssertTrue(button.isHittable, "\(name): the second tap picked a row instead (something covers the chat)")
        XCTAssertEqual(button.label, before, "\(name): the second tap picked a row (the effort level changed)")
        // And a third opens it again.
        at.tap()
        XCTAssertTrue(item.waitForExistence(timeout: 5), "\(name): the menu did not open again")
    }

    func testPlus() { toggle("Attach", row: "Photos & Videos", "plus") }
    func testMore() { toggle("composerMore", row: "Skills", "more") }
    func testEffort() { toggle("composerEffort", row: "Low", "effort") }
}
