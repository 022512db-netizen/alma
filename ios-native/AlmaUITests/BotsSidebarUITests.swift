import XCTest

/// The chat list's Bots and Rooms, as on the desktop's sidebar: every
/// enabled bot (Alma marked main), Manage and + on the header, the rooms
/// once there is one, each group's fold kept across launches; + opens
/// New Room with only a name and members (no mode).
final class BotsSidebarUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    private func launch(_ bots: String, layout: String = "recents", almaCard: Bool = false) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_THREADS_BOTS": bots,
                                 "ALMA_DEV_THREADS_LAYOUT": layout, "ALMA_DEV_THREADS_PERSONAL": almaCard ? "1" : "0"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        return app
    }

    /// The element labelled so, whatever SwiftUI made of it (a button, a
    /// selectable cell, a header).
    private func el(_ app: XCUIApplication, _ label: String) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: "label == %@", label)).firstMatch
    }

    private func gone(_ e: XCUIElement, _ message: String) {
        let p = XCTNSPredicateExpectation(predicate: NSPredicate(format: "exists == false"), object: e)
        XCTAssertEqual(XCTWaiter().wait(for: [p], timeout: 5), .completed, message)
    }

    func testBotsAndRoomsInTheList() {
        var app = launch("1")
        let botsHeader = el(app, "Bots")
        XCTAssertTrue(botsHeader.waitForExistence(timeout: 30), "no Bots header")
        XCTAssertTrue(el(app, "Designer").waitForExistence(timeout: 5), "bots of the user's own leave Bots open")
        XCTAssertTrue(el(app, "Fix the iOS archive on CI").exists, "the other chats went with the cards")
        XCTAssertTrue(el(app, "Product Manager").exists)
        let almaRow = app.descendants(matching: .any).matching(NSPredicate(format: "label == 'Alma' AND value == 'main'")).firstMatch
        XCTAssertTrue(almaRow.exists, "Alma's row isn't marked main")
        XCTAssertFalse(el(app, "Retired").exists, "a disabled bot is listed")
        XCTAssertTrue(app.buttons["Manage"].exists, "no Manage on the Bots header")
        XCTAssertTrue(el(app, "Rooms").exists, "no Rooms header with a room")
        let room = "Designer & Product Manager"
        XCTAssertTrue(el(app, room).exists, "the room isn't listed")
        assertNoCardChatsInTheList(app)
        shot("ios-sidebar-bots-rooms")

        // A fold is kept across launches.
        el(app, "Rooms").tap()
        gone(el(app, room), "Rooms didn't fold")
        app.terminate()
        app = launch("keep")
        XCTAssertTrue(el(app, "Rooms").waitForExistence(timeout: 30), "no Rooms header after relaunch")
        XCTAssertTrue(el(app, "Designer").waitForExistence(timeout: 5), "Bots folded with Rooms")
        XCTAssertFalse(el(app, room).exists, "the Rooms fold wasn't kept")
        el(app, "Rooms").tap()
        XCTAssertTrue(el(app, room).waitForExistence(timeout: 5), "Rooms didn't open again")

        // + → New Room: a name and members, nothing else; Create waits
        // for a bot.
        app.buttons["New Room"].firstMatch.tap()
        let create = app.buttons["Create"]
        XCTAssertTrue(create.waitForExistence(timeout: 5), "no New Room sheet")
        XCTAssertTrue(app.navigationBars["New Room"].exists, "the sheet isn't New Room")
        XCTAssertFalse(create.isEnabled, "Create with no bot picked")
        for word in ["Lead", "Roundtable", "Manual", "Mode", "Max turns", "Budget"] {
            XCTAssertFalse(el(app, word).exists, "New Room asks for \(word)")
        }
        app.buttons.matching(NSPredicate(format: "label CONTAINS 'Designer'")).firstMatch.tap()
        XCTAssertTrue(create.isEnabled, "Create stays off with a bot picked")
        shot("ios-sidebar-new-room")
        app.buttons["Cancel"].tap()
        gone(create, "Cancel left New Room up")

        // A bot's menu: New Room with it already picked.
        el(app, "Designer").press(forDuration: 1.2)
        let with = app.buttons["New Room with @designer"]
        XCTAssertTrue(with.waitForExistence(timeout: 5), "no New Room with @designer in the bot's menu")
        with.tap()
        XCTAssertTrue(create.waitForExistence(timeout: 5), "no New Room sheet from the menu")
        XCTAssertTrue(create.isEnabled, "the bot wasn't picked")
        app.buttons["Cancel"].tap()
        gone(create, "Cancel left New Room up")

        // Manage → the bots, their proposals and rooms.
        app.buttons["Manage"].tap()
        XCTAssertTrue(app.navigationBars["Bots & Rooms"].waitForExistence(timeout: 5), "Manage didn't open Bots & Rooms")
        shot("ios-sidebar-manage")
        app.buttons["Done"].tap()

        // A bot's row opens its 1:1 chat: its title beside the list too.
        let title = app.staticTexts.matching(NSPredicate(format: "label == %@", "Why is Friday's TestFlight build missing"))
        let before = title.count
        el(app, "Designer").tap()
        let opened = XCTNSPredicateExpectation(predicate: NSPredicate(format: "count > %d", before), object: title)
        XCTAssertEqual(XCTWaiter().wait(for: [opened], timeout: 5), .completed, "Designer's row didn't open its chat")
        shot("ios-sidebar-bot-dm")
    }

    /// Projects' cards: Bots and Rooms are cards of their own on top.
    func testBotsAndRoomsAsCards() {
        let app = launch("1", layout: "projects")
        XCTAssertTrue(el(app, "Bots").waitForExistence(timeout: 30), "no Bots card")
        XCTAssertTrue(el(app, "Designer").waitForExistence(timeout: 5))
        XCTAssertTrue(el(app, "Rooms").exists, "no Rooms card")
        XCTAssertTrue(el(app, "Designer & Product Manager").exists)
        assertNoCardChatsInTheList(app)
        XCTAssertTrue(el(app, "Fix the iOS archive on CI").exists, "the other chats went with them")
        shot("ios-sidebar-bots-cards")
    }

    /// Alma's card on top (an iPad with her home): she isn't a Bots row
    /// too, and the room is there once (Discord: yetone, "为什么有两个 all").
    func testAlmaCardOnTop() {
        let app = launch("1", almaCard: true)
        XCTAssertTrue(el(app, "Bots").waitForExistence(timeout: 30), "no Bots card")
        XCTAssertTrue(el(app, "Designer").waitForExistence(timeout: 5))
        let almaRow = app.descendants(matching: .any).matching(NSPredicate(format: "label == 'Alma' AND value == 'main'")).firstMatch
        XCTAssertFalse(almaRow.exists, "Alma is a Bots row under her own card")
        XCTAssertEqual(app.staticTexts.matching(NSPredicate(format: "label == %@", "Designer & Product Manager")).count, 1,
                       "the room is listed twice")
        assertNoCardChatsInTheList(app)
        shot("ios-sidebar-bots-alma-card")
    }

    /// The room's chat (c3) and Designer's 1:1 chat (c2) are in the cards,
    /// not in the chat list under them as well.
    private func assertNoCardChatsInTheList(_ app: XCUIApplication) {
        for title in ["Landing page hero copy", "Why is Friday's TestFlight build missing"] {
            XCTAssertFalse(app.staticTexts.matching(NSPredicate(format: "label == %@", title)).firstMatch.exists, "\(title) is in the chat list too")
        }
    }
}
