import XCTest

/// Quotes in an agent's chat (ALMA_DEV_SCREEN=herdr, ALMA_DEV_HERDR_CITE=1):
/// read back from the blockquote the message was sent with, as cite cards;
/// the one whose passage is in an answer above jumps there and marks it,
/// the other has no source. Then a quote waiting over the composer. PNGs
/// go to DESIGN_SHOTS_DIR (pass it as TEST_RUNNER_DESIGN_SHOTS_DIR).
final class HerdrCiteShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }

    private func shot(_ name: String) {
        guard let dir else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    private func open(_ env: [String: String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p3", "ALMA_DEV_HERDR_CITE": "1"].merging(env) { $1 }
        app.launch()
        return app
    }

    func testHerdrCiteCards() throws {
        let app = open([:])
        let cards = app.descendants(matching: .any).matching(identifier: "citeCard")
        XCTAssertTrue(cards.firstMatch.waitForExistence(timeout: 30), "a quoting message shows its cite card")
        sleep(2)
        XCTAssertEqual(cards.count, 2)
        // Read from the text alone: no "> " left in the bubbles.
        XCTAssertFalse(app.staticTexts.containing(NSPredicate(format: "label BEGINSWITH '>'")).firstMatch.exists)
        let sourced = app.buttons["Quote: only has an iOS 15 slice, so the linker skips it"]
        let lost = app.buttons["Quote: ld: framework 'SQLite' not found for architecture arm64"]
        XCTAssertTrue(sourced.isEnabled, "a passage from an answer above jumps")
        XCTAssertFalse(lost.isEnabled, "a passage the agent never wrote has nowhere to jump")
        shot("herdr-cite-1-cards")
        sourced.tap()
        usleep(700_000)
        shot("herdr-cite-2-jumped")
        XCTAssertTrue(app.descendants(matching: .any).matching(identifier: "citeMark").firstMatch.exists,
                      "the passage is marked in the agent's answer")
        app.terminate()

        let q = open(["ALMA_DEV_HERDR_QUOTE": "1"])
        XCTAssertTrue(q.buttons["cancelReply"].waitForExistence(timeout: 30), "the quote waits over the composer")
        sleep(2)
        shot("herdr-cite-3-composer")
        q.terminate()

        // Several quotes (X: @9Xiaorun80689): a card each over the
        // composer, each with its own ×; a message sent with two shows two.
        let m = open(["ALMA_DEV_HERDR_QUOTE": "1", "ALMA_DEV_HERDR_QUOTES": "2"])
        let cancels = m.buttons.matching(identifier: "cancelReply")
        XCTAssertTrue(cancels.firstMatch.waitForExistence(timeout: 30))
        sleep(2)
        XCTAssertEqual(cancels.count, 2, "a second quote adds a card")
        XCTAssertTrue(m.buttons["Quote: I rebuilt it for every slice"].exists, "a message's first quote is a card")
        XCTAssertTrue(m.buttons["Quote: the Mac target links the system SQLite"].exists, "and its second one too")
        shot("herdr-cite-4-several")
        cancels.firstMatch.tap()
        sleep(1)
        XCTAssertEqual(cancels.count, 1, "× takes off only its own card")
        shot("herdr-cite-5-one-left")
    }
}
