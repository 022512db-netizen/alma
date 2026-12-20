import XCTest

/// Alma | herdr | Remote Desktop fits whole wherever it shows: on a 375pt
/// phone's list and a Pro Max's, in Chinese and English. "远程桌面" had
/// been cut off at the list's edge (Discord: yetone, "也太丑了"). Each
/// segment keeps its full name for VoiceOver.
final class SideSwitchFitUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private func shot(_ name: String) {
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    private let languages: [(code: String, locale: String, remote: String)] = [
        ("zh-Hans", "zh_CN", "远程桌面"), ("en", "en_US", "Remote Desktop"),
    ]

    private func check(_ app: XCUIApplication, _ lang: (code: String, locale: String, remote: String), _ name: String) {
        func shown(_ id: String) -> XCUIElement? {
            app.buttons.matching(identifier: id).allElementsBoundByIndex.first { $0.isHittable }
        }
        XCTAssertTrue(app.buttons["side.screen"].firstMatch.waitForExistence(timeout: 20), "no side switch (\(name))")
        sleep(1)
        let window = app.windows.firstMatch.frame
        let segs = ["side.alma", "side.herdr", "side.screen"].compactMap(shown)
        // herdr's side shows once the computer is known to run it; the
        // fixture on a Pro Max can open before that, on Alma | Remote Desktop.
        XCTAssertGreaterThanOrEqual(segs.count, 2, "not every side can be tapped (\(name))")
        for (s, next) in zip(segs, segs.dropFirst()) {
            XCTAssertLessThanOrEqual(s.frame.maxX, next.frame.minX + 0.5, "segments overlap (\(name))")
        }
        for s in segs {
            XCTAssertTrue(window.contains(s.frame.insetBy(dx: 0.5, dy: 0.5)), "\(s.identifier) runs off the window (\(name)): \(s.frame)")
        }
        // Beside a page the list's layout switch under it marks the list's
        // right edge; the side switch stays inside it.
        if let gtd = app.buttons.matching(identifier: "GTD").allElementsBoundByIndex.first(where: { $0.isHittable }),
           let last = segs.last {
            XCTAssertLessThanOrEqual(last.frame.maxX, gtd.frame.maxX + 8, "the switch runs past the list (\(name)): \(last.frame) vs \(gtd.frame)")
        }
        XCTAssertEqual(shown("side.screen")?.label, lang.remote, "VoiceOver name (\(name))")
        if let herdr = shown("side.herdr") { XCTAssertEqual(herdr.label, "herdr") }
        shot(name)
    }

    func testPhoneList() throws {
        for lang in languages {
            let app = XCUIApplication()
            app.launchArguments = ["-AppleLanguages", "(\(lang.code))", "-AppleLocale", lang.locale]
            app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_THREADS_HERDR": "1"]
            app.launch()
            // An open Duo lists beside a page, with no tabs over the list.
            try XCTSkipIf(app.windows.firstMatch.frame.width > 440, "a phone's list, not one beside a page")
            check(app, lang, "side-switch-phone-\(lang.code)")
            app.terminate()
        }
    }
}
