import XCTest

/// A link opened in the app fills the screen, page and all, with nothing of
/// the chat left above it (Discord: EC). PNGs are kept as attachments.
@MainActor
final class InAppBrowserUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    func testInAppBrowserFillsTheScreen() {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_OPEN_URL": "https://example.com"]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        let page = app.webViews.firstMatch
        XCTAssertTrue(page.waitForExistence(timeout: 40), "no web page")
        sleep(4)
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = "in-app browser"
        a.lifetime = .keepAlways
        add(a)
        let screen = app.windows.firstMatch.frame
        // Nothing of the chat list shows around the page.
        XCTAssertFalse(app.buttons.matching(identifier: "threadsNewChat").firstMatch.isHittable, "the chat list is still there")
        XCTAssertLessThanOrEqual(page.frame.minY, screen.minY + 120, "the page starts \(page.frame.minY)pt down")
        print("PAGE_FRAME \(page.frame) SCREEN \(screen)")
        // No bar of its own above the page: the page's first line sits just
        // under the status bar, and the controls float at the bottom.
        let heading = page.otherElements["Example Domain"].firstMatch
        XCTAssertTrue(heading.waitForExistence(timeout: 20), "the page didn't load")
        sleep(2)
        let b = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        b.name = "in-app browser loaded"
        b.lifetime = .keepAlways
        add(b)
        print("HEADING \(heading.frame)")
        XCTAssertLessThan(heading.frame.minY, screen.minY + 140, "the page's first line is \(heading.frame.minY)pt down")
        let close = app.buttons["inAppBrowserClose"].firstMatch
        XCTAssertTrue(close.exists && close.isHittable, "no close button")
        XCTAssertGreaterThan(close.frame.minY, screen.midY, "the controls aren't at the bottom")
        XCTAssertTrue(app.buttons["inAppBrowserMore"].firstMatch.isHittable, "no more menu")
        // A link opens in place, and Back comes with it.
        page.links["Learn more"].firstMatch.tap()
        XCTAssertTrue(app.buttons["inAppBrowserBack"].firstMatch.waitForExistence(timeout: 20), "no Back after following a link")
        sleep(3)
        let c = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        c.name = "in-app browser second page"
        c.lifetime = .keepAlways
        add(c)
        // Scrolling down puts the controls away; back up brings them back.
        page.swipeUp(velocity: .slow)
        sleep(1)
        XCTAssertFalse(close.isHittable, "the controls stay over the page while scrolling down")
        page.swipeDown(velocity: .slow)
        sleep(1)
        XCTAssertTrue(close.isHittable, "the controls don't come back on scrolling up")
        close.tap()
        XCTAssertTrue(app.buttons.matching(identifier: "threadsNewChat").firstMatch.waitForExistence(timeout: 5),
                      "close didn't bring the app back")
    }
}
