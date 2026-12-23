import XCTest

/// Projects keeps where it was scrolled to across a switch to Recents and
/// back, and its projects menu sits in the Projects segment (Discord: Been).
/// Shots go to DESIGN_SHOTS_DIR when set.
final class ProjectsScrollMemoryUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    private func launch(_ lang: String, _ locale: String, many: Bool = true) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(\(lang))", "-AppleLocale", locale]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_THREADS_LAYOUT": "projects", "ALMA_DEV_THREADS_MANY": many ? "1" : "0"]
        app.launch()
        return app
    }

    /// Holding Projects slides the lens to either side as Recents and GTD
    /// do; only the glyph's end of the segment opens the projects menu
    /// (Discord: Been, "Projects 按住无法滑动到两侧").
    func testHoldingProjectsSlides() throws {
        let app = launch("en", "en_US")
        XCTAssertTrue(app.staticTexts["alma"].firstMatch.waitForExistence(timeout: 30))
        sleep(1)
        let seg = app.buttons["Projects"].firstMatch
        let menu = app.buttons["threadsProjectScope"].firstMatch
        XCTAssertTrue(menu.exists, "projects menu")
        print("SEGMENT \(seg.frame) MENU \(menu.frame)")
        XCTAssertLessThanOrEqual(menu.frame.width, 52, "the menu takes only the glyph's end (its label reaches 6pt past the switch)")

        for side in ["GTD", "Recents"] {
            if !seg.isSelected {
                seg.tap()
                sleep(2)
            }
            XCTAssertTrue(seg.isSelected, "on Projects before sliding to \(side)")
            let to = app.buttons[side].firstMatch
            seg.coordinate(withNormalizedOffset: CGVector(dx: 0.4, dy: 0.5))
                .press(forDuration: 0.5, thenDragTo: to.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)))
            sleep(2)
            shot("projects-held-to-\(side)")
            XCTAssertTrue(to.isSelected, "held Projects and slid to \(side)")
            XCTAssertFalse(app.buttons["All Projects"].exists, "no projects menu opened by the slide")
        }

        // The glyph still opens the menu.
        seg.tap()
        sleep(2)
        menu.tap()
        XCTAssertTrue(app.buttons["All Projects"].waitForExistence(timeout: 5), "glyph opens the projects menu")
        shot("projects-menu-from-glyph")
    }

    func testProjectsKeepsItsPlace() throws {
        let app = launch("en", "en_US")
        let first = app.staticTexts["alma"].firstMatch
        XCTAssertTrue(first.waitForExistence(timeout: 30))
        sleep(1)
        shot("projects-top-en")

        // The menu is in the Projects segment.
        let seg = app.buttons["Projects"].firstMatch
        let menu = app.buttons["threadsProjectScope"].firstMatch
        XCTAssertTrue(menu.exists, "projects menu")
        print("SEGMENT \(seg.frame) MENU \(menu.frame)")
        XCTAssertTrue(seg.frame.insetBy(dx: -2, dy: -4).contains(menu.frame), "menu \(menu.frame) inside the Projects segment \(seg.frame)")

        // Scroll down a few screens' worth.
        let list = app.collectionViews.firstMatch
        list.swipeUp(velocity: .slow)
        list.swipeUp(velocity: .slow)
        sleep(2)
        // A project header now on screen, under the switch.
        let switchBottom = seg.frame.maxY
        guard let name = (0..<8).map({ "project-\($0)" }).first(where: {
            let e = app.staticTexts[$0].firstMatch
            return e.exists && e.isHittable && e.frame.minY > switchBottom + 20
        }) else { return XCTFail("no project header on screen after scrolling") }
        let marker = app.staticTexts[name].firstMatch
        print("MARKER \(name) at \(marker.frame.minY)")
        let before = marker.frame.minY
        shot("projects-scrolled-en")

        app.buttons["Recents"].firstMatch.tap()
        sleep(1)
        app.buttons["Projects"].firstMatch.tap()
        sleep(2)
        shot("projects-back-en")
        XCTAssertTrue(marker.waitForExistence(timeout: 5), "\(name) back on screen")
        let after = marker.frame.minY
        print("PLACE before=\(before) after=\(after)")
        XCTAssertEqual(after, before, accuracy: 4, "Projects came back where it was")

        // GTD and back keeps it too.
        app.buttons["GTD"].firstMatch.tap()
        sleep(1)
        app.buttons["Projects"].firstMatch.tap()
        sleep(2)
        XCTAssertEqual(marker.frame.minY, before, accuracy: 4, "after GTD")

        // Through both other layouts before coming back, either way round
        // (Discord: Been, "Projects 切 Recents 再切 GTD 回 Projects").
        for hops in [["Recents", "GTD"], ["GTD", "Recents"]] {
            for h in hops {
                app.buttons[h].firstMatch.tap()
                sleep(1)
            }
            app.buttons["Projects"].firstMatch.tap()
            sleep(2)
            XCTAssertTrue(marker.waitForExistence(timeout: 5), "\(name) back after \(hops)")
            print("PLACE \(hops) after=\(marker.frame.minY)")
            XCTAssertEqual(marker.frame.minY, before, accuracy: 4, "after \(hops)")
        }

        // Tapping the picked segment opens the projects menu.
        menu.tap()
        XCTAssertTrue(app.buttons["All Projects"].firstMatch.waitForExistence(timeout: 5), "the menu opened")
        shot("projects-menu-en")
        app.terminate()

        let zh = launch("zh-Hans", "zh_CN")
        XCTAssertTrue(zh.staticTexts["alma"].firstMatch.waitForExistence(timeout: 30))
        sleep(1)
        shot("projects-top-zh")
        zh.terminate()
    }

    /// A phone has no layout tabs: its projects filter is in the layout
    /// menu, and nothing of it stands over the list (it pushed Bots and
    /// Rooms down on Projects only).
    func testPhoneFiltersFromTheLayoutMenu() throws {
        let app = launch("en", "en_US", many: false)
        XCTAssertTrue(app.staticTexts["website"].firstMatch.waitForExistence(timeout: 30))
        let layout = app.buttons["threadsLayoutMenu"].firstMatch
        try XCTSkipUnless(layout.exists, "the layout is on tabs here")
        XCTAssertFalse(app.buttons["threadsProjectScope"].exists, "a filter row stands over the list")
        layout.tap()
        let all = app.buttons["All Projects"].firstMatch
        XCTAssertTrue(all.waitForExistence(timeout: 8), "no filter in the layout menu")
        sleep(1)
        shot("phone-layout-menu")
        // Two in one go: the menu stays after a tick.
        for name in ["alma", "No project"] {
            app.buttons[name].firstMatch.tap()
            sleep(1)
            XCTAssertTrue(all.exists, "the menu closed at the tick on \(name)")
        }
        shot("phone-filter-ticked")
        // Beside the menu, clear of the tab bar.
        app.coordinate(withNormalizedOffset: CGVector(dx: 0.06, dy: 0.6)).tap()
        XCTAssertTrue(layout.waitForExistence(timeout: 8), "the menu did not close")
        XCTAssertTrue(app.staticTexts["alma"].firstMatch.waitForExistence(timeout: 8), "a ticked project is gone")
        XCTAssertTrue(app.staticTexts["No project"].firstMatch.exists, "a ticked group is gone")
        XCTAssertFalse(app.staticTexts["website"].firstMatch.exists, "the project not ticked still shows")
        shot("phone-filtered")
        // Leave every project shown for the tests after this one.
        layout.tap()
        XCTAssertTrue(all.waitForExistence(timeout: 8))
        all.tap()
        XCTAssertTrue(app.staticTexts["website"].firstMatch.waitForExistence(timeout: 8), "All Projects brings it back")
    }

    /// Scrolled, the rows pass under the switch's band without a block of
    /// another grey around it (Discord: Been, "对话列表上滑之后…区块分隔").
    func testScrolledBandShots() throws {
        for (look, name) in [("dark", "dark"), ("light", "light")] {
            let app = XCUIApplication()
            app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN", "-AppleInterfaceStyle", look == "dark" ? "Dark" : "Light"]
            app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_APPEARANCE": look,
                                     "ALMA_DEV_THREADS_LAYOUT": "projects", "ALMA_DEV_THREADS_MANY": "1", "ALMA_DEV_THREADS_PERSONAL": "1"]
            app.launch()
            // Been's way in: Alma's home, then its Chats button. There the
            // list draws its own header and the bar above it is hidden.
            let chats = app.buttons.matching(NSPredicate(format: "label IN {'Chats and search', '对话和搜索'}")).firstMatch
            XCTAssertTrue(chats.waitForExistence(timeout: 30), "no Chats button on Alma's home")
            chats.tap()
            XCTAssertTrue(app.staticTexts["alma"].firstMatch.waitForExistence(timeout: 30))
            sleep(1)
            shot("band-\(name)-0")
            let mid = app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.7))
            mid.press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.35)), withVelocity: .slow, thenHoldForDuration: 0.3)
            sleep(2)
            shot("band-\(name)-1")
            app.terminate()
        }
    }
}
