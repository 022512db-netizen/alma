import XCTest

/// The agent chat never rests blank around the keyboard: its rows stay on
/// screen as the keyboard comes up and goes down, again and again, at the
/// end of a long chat and part way up it ("有些情况下还是会突然看不到消息列表，
/// 需要关一下键盘或者滑动一下才能够看到"). Judged from the screen's pixels,
/// not the accessibility tree: a lazy stack that realized no row and one
/// that realized rows it never drew look the same to the reader.
final class HerdrKeyboardBlankUITests: XCTestCase {
    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    override func setUp() { continueAfterFailure = true }

    private func save(_ shot: XCUIScreenshot, _ name: String) {
        guard let dir else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? shot.pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    /// The share of sampled pixels in the reading area (under the header,
    /// over the composer, left of the rail) that differ from the page's
    /// own background. Text and bubbles give a few percent; a blank page 0.
    private func ink(_ app: XCUIApplication, _ name: String) -> Double {
        let shot = XCUIScreen.main.screenshot()
        save(shot, name)
        guard let cg = shot.image.cgImage else { return 1 }
        let scale = CGFloat(cg.width) / app.windows.firstMatch.frame.width
        let window = app.windows.firstMatch.frame
        let composerTop = app.textViews.firstMatch.exists ? app.textViews.firstMatch.frame.minY : window.maxY * 0.8
        // Under the header capsules, over the chips' line and the game
        // offer above the composer.
        let area = CGRect(x: window.minX + 16, y: window.minY + 130, width: window.width * 0.7, height: max(0, composerTop - 140 - (window.minY + 130)))
        guard area.height > 40 else { return 1 }
        let w = cg.width, h = cg.height
        guard let ctx = CGContext(data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4, space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return 1 }
        ctx.draw(cg, in: CGRect(x: 0, y: 0, width: w, height: h))
        guard let data = ctx.data?.assumingMemoryBound(to: UInt8.self) else { return 1 }
        func px(_ x: Int, _ y: Int) -> (Int, Int, Int) {
            let i = (y * w + x) * 4
            return (Int(data[i]), Int(data[i + 1]), Int(data[i + 2]))
        }
        let bg = px(Int(area.minX * scale) - 8, Int(area.midY * scale))
        var total = 0, inked = 0
        var y = area.minY
        while y < area.maxY {
            var x = area.minX
            while x < area.maxX {
                let p = px(min(w - 1, Int(x * scale)), min(h - 1, Int(y * scale)))
                if abs(p.0 - bg.0) + abs(p.1 - bg.1) + abs(p.2 - bg.2) > 40 { inked += 1 }
                total += 1
                x += 3
            }
            y += 3
        }
        return total == 0 ? 1 : Double(inked) / Double(total)
    }

    private func launch(_ env: [String: String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1"].merging(env) { $1 }
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-chat.water", "NO"]
        app.launch()
        XCTAssertTrue(app.textViews.firstMatch.waitForExistence(timeout: 30), "no composer")
        sleep(3)
        return app
    }

    private func keyboardUp(_ app: XCUIApplication) {
        app.textViews.firstMatch.tap()
        _ = app.keyboards.firstMatch.waitForExistence(timeout: 5)
    }

    private func keyboardDown(_ app: XCUIApplication) {
        // A tap on the conversation puts the keyboard away.
        app.windows.firstMatch.coordinate(withNormalizedOffset: CGVector(dx: 0.4, dy: 0.35)).tap()
        let gone = XCTNSPredicateExpectation(predicate: NSPredicate(format: "exists == false"), object: app.keyboards.firstMatch)
        _ = XCTWaiter().wait(for: [gone], timeout: 5)
    }

    private var rounds: Int { Int(ProcessInfo.processInfo.environment["KB_ROUNDS"] ?? "") ?? 12 }

    /// Waits up to `limit` seconds for the reading area to show rows again;
    /// the seconds it took, or nil if it stayed blank.
    private func rows(_ app: XCUIApplication, _ name: String, within limit: Double) -> Double? {
        let start = Date()
        var n = 0
        repeat {
            let ink = ink(app, "\(name)-\(n)")
            n += 1
            if ink >= 0.004 { return Date().timeIntervalSince(start) }
            usleep(250_000)
        } while Date().timeIntervalSince(start) < limit
        return nil
    }

    /// Up and down at the end of a long chat, with a scroll up the chat
    /// every third round, each time waiting for rows within `limit`.
    private func cycle(_ app: XCUIApplication, _ tag: String, settle: UInt32 = 2, limit: Double = 0.1) {
        var blanks: [String] = []
        for i in 0..<rounds {
            keyboardUp(app)
            sleep(settle)
            let up = rows(app, "\(tag)-\(i)-up", within: limit)
            print("KBBLANK \(tag) round=\(i) up=\(up.map { String(format: "%.2fs", $0) } ?? "BLANK")")
            if up == nil { blanks.append("\(tag) \(i) keyboard up") }
            keyboardDown(app)
            sleep(settle)
            let down = rows(app, "\(tag)-\(i)-down", within: limit)
            print("KBBLANK \(tag) round=\(i) down=\(down.map { String(format: "%.2fs", $0) } ?? "BLANK")")
            if down == nil { blanks.append("\(tag) \(i) keyboard down") }
            if i % 3 == 2 {
                app.scrollViews.firstMatch.swipeDown(velocity: .slow)
                sleep(1)
            }
        }
        XCTAssertTrue(blanks.isEmpty, "blank chat: \(blanks)")
    }

    /// A long chat (300 items) ending in a reply.
    func testLongChatKeepsRowsAroundTheKeyboard() {
        let app = launch(["ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_HERDR_LONG": ProcessInfo.processInfo.environment["KB_LONG"] ?? "300"])
        cycle(app, "long")
    }

    /// A finished turn ending on offers: the chips' line comes and goes
    /// with the keyboard over the reply.
    func testOfferChatKeepsRowsAroundTheKeyboard() {
        let app = launch(["ALMA_DEV_HERDR_OPEN": "p1", "ALMA_DEV_HERDR_OFFER": "1"])
        cycle(app, "offer")
    }

    /// The simulator never goes blank by itself, so the page is thrown
    /// where no row is laid out each time the keyboard moves (the state
    /// the phone was seen in): the rows are back on their own within two
    /// seconds, no finger, no keyboard. KB_CONTROL=1 turns the
    /// watch off, and then the page must stay blank (the test fails).
    func testThrownPageComesBack() {
        var env = ["ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_HERDR_LONG": "300", "ALMA_DEV_BLANK_THROW": "1"]
        if ProcessInfo.processInfo.environment["KB_CONTROL"] == "1" { env["ALMA_DEV_BLANK_WATCH_OFF"] = "1" }
        let app = launch(env)
        cycle(app, "thrown", settle: 2, limit: 0.1)
    }

    /// Thrown, and the nudge doing nothing: the rebuild brings the rows back.
    func testThrownPageIsRebuilt() {
        let app = launch(["ALMA_DEV_HERDR_OPEN": "p4", "ALMA_DEV_HERDR_LONG": "300", "ALMA_DEV_BLANK_THROW": "1", "ALMA_DEV_BLANK_STUCK": "1"])
        cycle(app, "rebuilt", settle: 2, limit: 4.5)
    }
}
