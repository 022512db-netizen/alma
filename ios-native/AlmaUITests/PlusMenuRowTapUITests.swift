import XCTest

/// The + menu's lowest row lies over the composer's field, whose
/// interactive glass took the taps on its words: they take a tap as well
/// as its icon, which lies over +, with the keyboard down and up (Discord:
/// Been). ALMA_DEV_SCREEN=threads with a chat open.
final class PlusMenuRowTapUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private func launch() -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_THREADS_OPEN": "c2"]
        app.launch()
        return app
    }

    private func shot(_ app: XCUIApplication, _ name: String) {
        let a = XCTAttachment(screenshot: app.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    /// Opens +, taps its lowest row (Photos & Videos) at `fraction` of its
    /// width, and says whether the photo picker came up.
    private func tapLowestRow(_ app: XCUIApplication, at fraction: CGFloat, _ name: String, overlaps: Bool = true) -> Bool {
        let attach = app.buttons["Attach"]
        XCTAssertTrue(attach.waitForExistence(timeout: 30), "no + in the composer")
        XCTAssertFalse(app.descendants(matching: .any)["attachMenuOpen"].exists, "the field's glass was still before the menu opened")
        attach.tap()
        let item = app.buttons["Photos & Videos"]
        XCTAssertTrue(item.waitForExistence(timeout: 5), "the + menu did not open")
        sleep(1)
        let f = item.frame
        let still = app.descendants(matching: .any)["attachMenuOpen"]
        XCTAssertTrue(still.exists, "the field's glass stayed interactive under the open menu")
        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch.frame
        print("PLUSROW \(name) row=\(f) attach=\(attach.frame) field=\(field)")
        // With the keyboard up the composer's height above it varies; the
        // row reaches the field there only on some keyboards.
        if overlaps {
            XCTAssertGreaterThan(f.maxY, field.minY, "the lowest row no longer reaches the field: this test proves nothing")
        }
        shot(app, "\(name)-menu")
        app.coordinate(withNormalizedOffset: .zero)
            .withOffset(CGVector(dx: f.minX + f.width * fraction, dy: f.midY)).tap()
        // The picker is another process's view; its Cancel shows in ours.
        let cancel = app.buttons.matching(NSPredicate(format: "label IN {'Cancel', 'Close'}")).firstMatch
        let picker = cancel.waitForExistence(timeout: 8)
        shot(app, "\(name)-after")
        print("PLUSROW \(name) picker=\(picker) menuStillOpen=\(item.exists)")
        if picker {
            cancel.tap()
            _ = cancel.waitForNonExistence(timeout: 5)
        } else if item.exists {
            app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.2)).tap()
        }
        sleep(1)
        // Closed: the field's glass answers a press again.
        XCTAssertFalse(app.descendants(matching: .any)["attachMenuOpen"].exists, "the field's glass stayed still after the menu closed")
        return picker
    }

    func testTheLowestRowTakesATapOnItsWords() {
        let app = launch()
        XCTAssertTrue(app.buttons["Attach"].waitForExistence(timeout: 30))
        sleep(2)
        XCTAssertTrue(tapLowestRow(app, at: 0.12, "down-icon"), "keyboard down: the icon took no tap")
        XCTAssertTrue(tapLowestRow(app, at: 0.6, "down-words"), "keyboard down: the words took no tap")

        let field = app.descendants(matching: .any).matching(identifier: "composerField").firstMatch
        field.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5), "no keyboard")
        sleep(1)
        XCTAssertTrue(tapLowestRow(app, at: 0.12, "up-icon", overlaps: false), "keyboard up: the icon took no tap")
        if !app.keyboards.firstMatch.exists { field.tap(); sleep(1) }
        XCTAssertTrue(tapLowestRow(app, at: 0.6, "up-words", overlaps: false), "keyboard up: the words took no tap")
    }
}
