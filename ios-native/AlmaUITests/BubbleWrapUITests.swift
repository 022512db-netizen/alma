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
            let item = app.buttons.matching(NSPredicate(format: "label IN %@", ["Firewood", "劈柴"])).firstMatch
            // A tap while the sheet is still settling can miss the menu.
            app.buttons["agentGameSwitcher"].tap()
            if !item.waitForExistence(timeout: 3) { app.buttons["agentGameSwitcher"].tap() }
            XCTAssertTrue(item.waitForExistence(timeout: 5), "the switcher offers no firewood")
            item.tap()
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

        app.terminate()
        app.launch()
        openGame(app)
        XCTAssertTrue(yard.waitForExistence(timeout: 5), "Firewood wasn't kept as the game")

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

    /// The kitten's fish garden: a tap plants a fish in bare soil, taps
    /// water it up to a tree hung with fish, and the next tap picks them
    /// into the basket, which the header counts.
    func testFishGarden() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_BUBBLES": "tip", "ALMA_DEV_FISH": "empty"]
        app.launchArguments = ["-agentGames.game", "fish"]
        app.launch()
        openGame(app)
        let plot = app.buttons["fishPlot0"]
        XCTAssertTrue(plot.waitForExistence(timeout: 5), "no fish garden")
        XCTAssertTrue(app.staticTexts["fishHint"].exists, "an empty garden says how to start")
        let score = app.staticTexts["agentGameScore"].firstMatch
        func picked() -> Int { Int(score.label.filter(\.isNumber)) ?? -1 }
        let before = picked()
        XCTAssertGreaterThanOrEqual(before, 0, "no count in the header: \(score.label)")
        for want in 1...4 {
            plot.tap()
            sleep(1)
            XCTAssertEqual(plot.value as? String, "\(want)", "tap \(want) didn't grow the plot")
            if want == 1 { XCTAssertFalse(app.staticTexts["fishHint"].exists, "the hint stayed after planting") }
            if want == 2 { shot("fish-sprout") }
        }
        shot("fish-ripe")
        plot.tap()
        usleep(300_000)
        shot("fish-flying")
        sleep(1)
        XCTAssertEqual(plot.value as? String, "0", "picking didn't clear the plot")
        XCTAssertEqual(picked(), before + 3, "the basket didn't count three fish")
        app.buttons["fishKitten"].tap()
        shot("fish-petted")

        // Back to the bubbles, as the other tests expect to find them.
        app.buttons["agentGameSwitcher"].tap()
        let bubbles = app.buttons.matching(NSPredicate(format: "label IN %@", ["Bubble Wrap", "捏泡泡"])).firstMatch
        XCTAssertTrue(bubbles.waitForExistence(timeout: 5))
        bubbles.tap()
    }

    private func openGame(_ app: XCUIApplication) {
        let tip = app.buttons["bubbleWrapTip"]
        XCTAssertTrue(tip.waitForExistence(timeout: 30), "no hint over the working bar")
        tip.tap()
        XCTAssertTrue(app.buttons["bubbleWrapClose"].waitForExistence(timeout: 10), "the hint didn't open the game")
    }
}
