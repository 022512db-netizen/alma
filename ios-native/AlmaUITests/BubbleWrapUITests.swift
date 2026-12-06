import XCTest

/// The bubble wrap off the working bar, against the stand-in Mac: the hint
/// opens it, a press pops a bubble, a finger rolled across the film pops
/// several and doesn't pull the sheet down, and Close puts it away.
/// Stills go to DESIGN_SHOTS_DIR when it's given.
final class BubbleWrapUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        let still = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        still.name = "bubbles-\(name)"; still.lifetime = .keepAlways; add(still)
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("bubbles-\(name).png"))
    }

    private func popped(_ app: XCUIApplication) -> Int {
        let label = app.staticTexts["agentGameScore"].firstMatch.label
        return Int(label.split(separator: " ").first ?? "") ?? -1
    }

    func testPopAndRoll() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_BUBBLES": "tip"]
        app.launchArguments = ["-agentGames.game", "bubbles"]
        app.launch()
        let tip = app.buttons["bubbleWrapTip"]
        XCTAssertTrue(tip.waitForExistence(timeout: 30), "no hint over the working bar")
        tip.tap()
        sleep(1)
        shot("opened")
        let close = app.buttons["bubbleWrapClose"]
        XCTAssertTrue(close.waitForExistence(timeout: 10), "the hint didn't open the bubble wrap")
        let film = app.descendants(matching: .any)["bubbleWrapFilm"].firstMatch
        XCTAssertTrue(film.waitForExistence(timeout: 5), "no film in the bubble wrap")
        sleep(1)
        // The film is kept between visits; start on a new one.
        if popped(app) != 0 {
            app.buttons["bubbleWrapFresh"].tap()
            sleep(2)
        }
        XCTAssertEqual(popped(app), 0)

        // A press held a moment: one bubble (held long enough for an
        // under-filled one too).
        let first = film.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        first.press(forDuration: 1.0)
        sleep(1)
        XCTAssertEqual(popped(app), 1, "a held press didn't pop a bubble")

        // Rolled down the film: several, and the sheet stays up.
        let top = film.coordinate(withNormalizedOffset: CGVector(dx: 0.2, dy: 0.1))
        let bottom = film.coordinate(withNormalizedOffset: CGVector(dx: 0.2, dy: 0.9))
        top.press(forDuration: 0.3, thenDragTo: bottom, withVelocity: 120, thenHoldForDuration: 0.3)
        sleep(1)
        shot("rolled")
        XCTAssertTrue(film.exists, "rolling a finger down the film pulled the sheet down")
        XCTAssertGreaterThan(popped(app), 2, "rolling across popped nothing")

        // A quick swipe across: a row bursts, though the finger never
        // stops on any one bubble. Three passes 12pt apart, so one of them
        // runs along a row's middles whatever the grid.
        let before = popped(app)
        for dy in [0.30, 0.33, 0.36] {
            let left = film.coordinate(withNormalizedOffset: CGVector(dx: 0.03, dy: dy))
            let right = film.coordinate(withNormalizedOffset: CGVector(dx: 0.97, dy: dy))
            left.press(forDuration: 0.02, thenDragTo: right, withVelocity: 2000, thenHoldForDuration: 0)
        }
        sleep(1)
        shot("swiped")
        XCTAssertGreaterThanOrEqual(popped(app) - before, 4, "a quick swipe across didn't burst a row")

        close.tap()
        XCTAssertTrue(film.waitForNonExistence(timeout: 5), "Close didn't put it away")
        // The hint is used for this turn.
        XCTAssertFalse(tip.exists, "the hint came back after the bubble wrap was opened")
    }

    /// An under-filled bubble (X: @Gyteng) only squashes under a quick
    /// press, doesn't burst under a rolling finger, and gives to a firm hold.
    func testUnderFilledBubbles() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_BUBBLES": "tip,soft"]
        app.launchArguments = ["-agentGames.game", "bubbles"]
        app.launch()
        let tip = app.buttons["bubbleWrapTip"]
        XCTAssertTrue(tip.waitForExistence(timeout: 30), "no hint over the working bar")
        tip.tap()
        let film = app.descendants(matching: .any)["bubbleWrapFilm"].firstMatch
        XCTAssertTrue(film.waitForExistence(timeout: 10), "no film in the bubble wrap")
        sleep(1)
        if popped(app) != 0 {
            app.buttons["bubbleWrapFresh"].tap()
            sleep(2)
        }
        XCTAssertEqual(popped(app), 0)
        let mid = film.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        mid.press(forDuration: 0.2)
        sleep(1)
        XCTAssertEqual(popped(app), 0, "a quick press burst an under-filled bubble")
        let top = film.coordinate(withNormalizedOffset: CGVector(dx: 0.2, dy: 0.1))
        let bottom = film.coordinate(withNormalizedOffset: CGVector(dx: 0.2, dy: 0.9))
        top.press(forDuration: 0.05, thenDragTo: bottom, withVelocity: 1500, thenHoldForDuration: 0)
        sleep(1)
        XCTAssertEqual(popped(app), 0, "a rolling finger burst under-filled bubbles")
        shot("soft-pressed")
        mid.press(forDuration: 1.0)
        sleep(1)
        XCTAssertEqual(popped(app), 1, "a firm hold didn't burst an under-filled bubble")
        shot("soft-popped")
    }

    /// Roll Up curls the film into a tube; two fingers turned on it wring
    /// it and bubbles give; Unroll lays it flat with the popped ones shown.
    func testRollAndWring() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_BUBBLES": "tip"]
        app.launchArguments = ["-agentGames.game", "bubbles"]
        app.launch()
        let tip = app.buttons["bubbleWrapTip"]
        XCTAssertTrue(tip.waitForExistence(timeout: 30), "no hint over the working bar")
        tip.tap()
        let film = app.descendants(matching: .any)["bubbleWrapFilm"].firstMatch
        XCTAssertTrue(film.waitForExistence(timeout: 10), "no film in the bubble wrap")
        sleep(1)
        if popped(app) != 0 {
            app.buttons["bubbleWrapFresh"].tap()
            sleep(2)
        }
        XCTAssertEqual(popped(app), 0)

        let roll = app.buttons["bubbleWrapRoll"]
        XCTAssertTrue(roll.exists, "no Roll Up")
        let rollUp = roll.label
        roll.tap()
        sleep(1)
        shot("tube")
        XCTAssertEqual(popped(app), 0, "rolling it up popped bubbles")
        XCTAssertNotEqual(roll.label, rollUp, "Roll Up didn't turn into Unroll")

        for (i, turn) in [1.4, -1.4, 1.4, -1.4].enumerated() {
            film.rotate(turn, withVelocity: turn > 0 ? 4 : -4)
            if i == 2 { shot("wrung") }
        }
        sleep(1)
        let wrung = popped(app)
        XCTAssertGreaterThan(wrung, 3, "wringing the tube popped nothing")

        roll.tap()
        sleep(1)
        shot("unrolled")
        XCTAssertEqual(roll.label, rollUp)
        XCTAssertEqual(popped(app), wrung, "unrolling changed the count")
    }

    /// The header's switcher picks Firewood, which is shapiro500's own
    /// page; it loads and takes a tap. The choice is still there after the
    /// app is quit and opened again.
    func testFirewoodSwitchAndKeep() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_BUBBLES": "tip"]
        app.launch()
        openGame(app)
        let yard = app.descendants(matching: .any)["firewoodYard"].firstMatch
        if !yard.exists {
            pickGame(app, ["Firewood", "劈柴"])
        }
        XCTAssertTrue(yard.waitForExistence(timeout: 5), "picking Firewood didn't open it")
        // shapiro500's page is up once our spinner gives way to it (the
        // page then counts its own 3D assets in).
        let page = app.webViews.firstMatch
        XCTAssertTrue(page.waitForExistence(timeout: 30), "no web view for Firewood")
        let up = expectation(for: NSPredicate(format: "count == 0"), evaluatedWith: yard.activityIndicators)
        wait(for: [up], timeout: 30)
        XCTAssertFalse(yard.buttons["firewoodRetry"].exists, "shapiro500's page didn't load")
        sleep(8)
        shot("firewood-loaded")
        page.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.45)).tap()
        sleep(2)
        shot("firewood")

        // The page is kept for the app's life: another game, or closing the
        // sheet, doesn't load it again (the pile would be gone).
        let loads = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'firewood loads'")).firstMatch
        XCTAssertTrue(loads.waitForExistence(timeout: 5), "no load count")
        let before = loads.label
        pickGame(app, ["Bubble Wrap", "捏泡泡"])
        XCTAssertTrue(app.descendants(matching: .any)["bubbleWrapFilm"].firstMatch.waitForExistence(timeout: 5))
        pickGame(app, ["Firewood", "劈柴"])
        XCTAssertTrue(yard.waitForExistence(timeout: 5))
        XCTAssertEqual(yard.activityIndicators.count, 0, "Firewood loaded again after a switch")
        XCTAssertEqual(loads.label, before, "Firewood loaded again after a switch")
        app.buttons["bubbleWrapClose"].tap()
        XCTAssertTrue(app.buttons["bubbleWrapClose"].waitForNonExistence(timeout: 5), "the sheet didn't close")
        // Opened once this turn, the hint is gone; Alma in the bar opens it again.
        let alma = app.descendants(matching: .any)["workingBarAlma"].firstMatch
        XCTAssertTrue(alma.waitForExistence(timeout: 5), "no Alma in the working bar")
        alma.tap()
        XCTAssertTrue(app.buttons["bubbleWrapClose"].waitForExistence(timeout: 10), "Alma didn't open the game again")
        XCTAssertTrue(yard.waitForExistence(timeout: 5), "Firewood wasn't kept as the game")
        XCTAssertEqual(yard.activityIndicators.count, 0, "Firewood loaded again after the sheet closed")
        XCTAssertEqual(loads.label, before, "Firewood loaded again after the sheet closed")
        shot("firewood-kept")

        app.terminate()
        app.launch()
        openGame(app)
        XCTAssertTrue(yard.waitForExistence(timeout: 5), "Firewood wasn't kept as the game")

        // Back to the bubbles, as the other test expects to find them.
        pickGame(app, ["Bubble Wrap", "捏泡泡"])
        sleep(1)
        shot("back")
        XCTAssertTrue(app.descendants(matching: .any)["bubbleWrapFilm"].firstMatch.waitForExistence(timeout: 5),
                      "switching back didn't bring the bubbles")
    }

    /// Chocolate Chips: the page comes up with its score in the header,
    /// a melt can be started, and it is still under way after a relaunch.
    func testCookieChips() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_BUBBLES": "tip", "ALMA_DEV_COOKIE": "fill"]
        app.launch()
        openGame(app)
        let table = app.descendants(matching: .any)["cookieTable"].firstMatch
        if !table.exists {
            pickGame(app, ["Chocolate Chips", "抠巧克力豆"])
        }
        XCTAssertTrue(table.waitForExistence(timeout: 5), "picking Chocolate Chips didn't open it")
        let score = app.descendants(matching: .any)["agentGameScore"].firstMatch
        let counted = expectation(for: NSPredicate(format: "label CONTAINS '/ 13' OR label CONTAINS '融化' OR label CONTAINS 'Melting'"), evaluatedWith: score)
        if XCTWaiter().wait(for: [counted], timeout: 20) != .completed {
            shot("cookie-stuck")
            XCTFail("the score reads \(score.exists ? "'\(score.label)'" : "nothing")")
            return
        }
        sleep(1)
        shot("cookie")

        let page = app.webViews.firstMatch
        if score.label.contains("/ 13") {
            let melt = page.buttons.matching(NSPredicate(format: "label IN %@", ["Melt", "融化"])).firstMatch
            XCTAssertTrue(melt.waitForExistence(timeout: 5), "no Melt button on the page")
            melt.tap()
            sleep(1)
            shot("cookie-moulds")
            // The heart, the first of the moulds across the top of the table.
            page.coordinate(withNormalizedOffset: CGVector(dx: 0.14, dy: 0.37)).tap()
        }
        let melting = expectation(for: NSPredicate(format: "label CONTAINS '·'"), evaluatedWith: score)
        wait(for: [melting], timeout: 10)
        sleep(6)
        shot("cookie-bath")
        let shape = score.label

        app.terminate()
        app.launch()
        openGame(app)
        XCTAssertTrue(table.waitForExistence(timeout: 5), "Chocolate Chips wasn't kept as the game")
        let kept = expectation(for: NSPredicate(format: "label == %@", shape), evaluatedWith: score)
        wait(for: [kept], timeout: 20)
        shot("cookie-resumed")

        // Back to the bubbles, as the other tests expect to find them.
        pickGame(app, ["Bubble Wrap", "捏泡泡"])
        XCTAssertTrue(app.descendants(matching: .any)["bubbleWrapFilm"].firstMatch.waitForExistence(timeout: 5),
                      "switching back didn't bring the bubbles")
    }

    /// A sheet popped to the last bubble is kept: Keepsakes shows it with
    /// the others, newest first, and one tapped opens large.
    func testKeepsakes() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_BUBBLES": "tip,kept,all"]
        app.launchArguments = ["-agentGames.game", "bubbles"]
        app.launch()
        openGame(app)
        let footer = app.staticTexts["bubbleWrapFooter"].firstMatch
        let keptButton = app.buttons["bubbleWrapKept"]
        XCTAssertTrue(keptButton.waitForExistence(timeout: 10), "no Keepsakes with sheets kept")
        XCTAssertTrue(footer.waitFor(["Sheet kept", "收进珍藏了"], timeout: 12), "a sheet popped clean wasn't kept: \(footer.label)")
        sleep(2)
        shot("kept-new-sheet")
        keptButton.tap()
        let cells = app.buttons.matching(identifier: "bubbleKeepsake")
        XCTAssertTrue(cells.firstMatch.waitForExistence(timeout: 5), "Keepsakes shows no sheets")
        sleep(1)
        shot("keepsakes")
        XCTAssertEqual(cells.count, 6, "five kept before and the one just popped")
        XCTAssertTrue(["Sheets kept: 6", "珍藏了 6 张"].contains(footer.label), footer.label)
        // Newest first.
        XCTAssertTrue(cells.firstMatch.label.contains("6"), cells.firstMatch.label)
        cells.firstMatch.tap()
        XCTAssertTrue(footer.waitFor(prefix: ["Sheet 6 · ", "第 6 张 · "], timeout: 5), "the footer doesn't name the sheet open: \(footer.label)")
        XCTAssertTrue(app.descendants(matching: .any)["bubbleKeepsakeLarge"].firstMatch.waitForExistence(timeout: 5), "a kept sheet didn't open large")
        sleep(1)
        shot("keepsake-large")
        app.buttons["bubbleWrapKeptBack"].tap()
        XCTAssertTrue(cells.firstMatch.waitForExistence(timeout: 3), "Back didn't go back to the keepsakes")
        app.buttons["bubbleWrapKeptBack"].tap()
        XCTAssertTrue(app.buttons["bubbleWrapFresh"].waitForExistence(timeout: 3), "Back didn't go back to the film")
    }

    /// Picks a game from the header's menu. A tap while the sheet or the
    /// menu is still moving can miss, so it opens the menu again until the
    /// item can be hit.
    private func pickGame(_ app: XCUIApplication, _ labels: [String]) {
        let item = app.buttons.matching(NSPredicate(format: "label IN %@", labels)).firstMatch
        for _ in 0..<3 {
            app.buttons["agentGameSwitcher"].tap()
            if item.waitForExistence(timeout: 3) {
                let hittable = XCTNSPredicateExpectation(predicate: NSPredicate(format: "hittable == true"), object: item)
                if XCTWaiter().wait(for: [hittable], timeout: 3) == .completed { item.tap(); return }
            }
            // Open but out of reach: close it, and open it again.
            if item.exists { app.buttons["agentGameSwitcher"].tap() }
            sleep(1)
        }
        XCTFail("the switcher offers no \(labels[0])")
    }

    private func openGame(_ app: XCUIApplication) {
        let tip = app.buttons["bubbleWrapTip"]
        XCTAssertTrue(tip.waitForExistence(timeout: 30), "no hint over the working bar")
        tip.tap()
        XCTAssertTrue(app.buttons["bubbleWrapClose"].waitForExistence(timeout: 10), "the hint didn't open the game")
    }
}

private extension XCUIElement {
    func waitFor(_ labels: [String], timeout: TimeInterval) -> Bool {
        let done = XCTNSPredicateExpectation(predicate: NSPredicate(format: "label IN %@", labels), object: self)
        return XCTWaiter().wait(for: [done], timeout: timeout) == .completed
    }

    func waitFor(prefix: [String], timeout: TimeInterval) -> Bool {
        let any = NSCompoundPredicate(orPredicateWithSubpredicates: prefix.map { NSPredicate(format: "label BEGINSWITH %@", $0) })
        let done = XCTNSPredicateExpectation(predicate: any, object: self)
        return XCTWaiter().wait(for: [done], timeout: timeout) == .completed
    }
}
