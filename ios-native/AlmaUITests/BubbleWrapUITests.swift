import XCTest

/// The bubble wrap off the working bar, against the stand-in Mac: the hint
/// opens it, a press pops a bubble, a finger rolled across the film pops
/// several and doesn't pull the sheet down, and Close puts it away.
/// Stills go to DESIGN_SHOTS_DIR when it's given.
final class BubbleWrapUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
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

        // A press held a moment: one bubble.
        let first = film.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        first.press(forDuration: 0.4)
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

    /// The header's switcher picks the woodyard; blows split rounds and
    /// count them; the count and the choice are still there after the app
    /// is quit and opened again.
    func testFirewoodSwitchAndKeep() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_BUBBLES": "tip",
                                 "ALMA_DEV_FIREWOOD": "fresh"]
        app.launch()
        openGame(app)
        let yard = app.descendants(matching: .any)["firewoodYard"].firstMatch
        if !yard.exists {
            let item = app.buttons.matching(NSPredicate(format: "label IN %@", ["Firewood", "劈柴"])).firstMatch
            // A tap while the sheet is still settling can miss the menu.
            app.buttons["agentGameSwitcher"].tap()
            if !item.waitForExistence(timeout: 3) { app.buttons["agentGameSwitcher"].tap() }
            XCTAssertTrue(item.waitForExistence(timeout: 5), "the switcher offers no firewood")
            item.tap()
        }
        XCTAssertTrue(yard.waitForExistence(timeout: 5), "picking Firewood didn't open the woodyard")
        sleep(1)
        let before = split(app)
        XCTAssertGreaterThanOrEqual(before, 0, "no split count in the header")
        // Turn the wood on the block, then blow after blow on one spot: the
        // first goes through, the rest fall in the slot it left.
        yard.coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.6))
            .press(forDuration: 0.05, thenDragTo: yard.coordinate(withNormalizedOffset: CGVector(dx: 0.7, dy: 0.6)))
        sleep(1)
        for _ in 0..<7 {
            yard.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.6)).tap()
            usleep(900_000)
        }
        sleep(1)
        shot("firewood")
        let after = split(app)
        XCTAssertGreaterThan(after, before, "seven blows split nothing")

        app.terminate()
        app.launchEnvironment["ALMA_DEV_FIREWOOD"] = nil
        app.launch()
        openGame(app)
        XCTAssertTrue(yard.waitForExistence(timeout: 5), "the woodyard wasn't kept as the game")
        XCTAssertEqual(split(app), after, "the split count wasn't kept")

        // Back to the bubbles, as the other test expects to find them.
        app.buttons["agentGameSwitcher"].tap()
        let bubbles = app.buttons.matching(NSPredicate(format: "label IN %@", ["Bubble Wrap", "捏泡泡"])).firstMatch
        XCTAssertTrue(bubbles.waitForExistence(timeout: 5))
        bubbles.tap()
        sleep(1)
        shot("back")
        XCTAssertTrue(app.descendants(matching: .any)["bubbleWrapFilm"].firstMatch.waitForExistence(timeout: 5),
                      "switching back didn't bring the bubbles")
    }

    private func openGame(_ app: XCUIApplication) {
        let tip = app.buttons["bubbleWrapTip"]
        XCTAssertTrue(tip.waitForExistence(timeout: 30), "no hint over the working bar")
        tip.tap()
        XCTAssertTrue(app.buttons["bubbleWrapClose"].waitForExistence(timeout: 10), "the hint didn't open the game")
    }

    private func split(_ app: XCUIApplication) -> Int {
        let label = app.staticTexts["agentGameScore"].firstMatch.label
        return Int(label.filter(\.isNumber)) ?? -1
    }

    /// The agent stops for an Allow while the sheet is up: the strip says it
    /// needs you, in its colour, with the way back (X: @lanyang_ai).
    func testNeedsYouWhileWorking() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_BUBBLES": "open,ask"]
        app.launchArguments = ["-agentGames.game", "bubbles", "-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        XCTAssertTrue(app.buttons["bubbleWrapClose"].waitForExistence(timeout: 30), "the bubble wrap didn't open")
        shot("ask-0-working")
        let back = app.buttons["bubbleWrapBack"]
        XCTAssertTrue(back.waitForExistence(timeout: 10), "no way back once the agent asks")
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label ENDSWITH 'needs you'")).firstMatch.exists,
                      "the strip doesn't say the agent needs you")
        sleep(1)
        shot("ask-1-needs-you")
        back.tap()
        XCTAssertTrue(app.buttons["bubbleWrapClose"].waitForNonExistence(timeout: 5), "Back to Chat didn't close the sheet")
    }
}
