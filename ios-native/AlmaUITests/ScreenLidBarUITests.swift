import XCTest

/// Half folded, the keys lit: the page's bar is a band across the lid's top
/// edge, in the black above the computer's picture: close and the status at
/// the left, Control, mouse, mic and keys at the right. The deck keeps only
/// the keys and the trackpad, and the bar never covers a point of the
/// picture (photo, a Duo half folded, 2026-11-30 15:25). Rects and shots
/// go to DESIGN_SHOTS_DIR when it is set.
@MainActor
final class ScreenLidBarUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private func launch(fit: Bool) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_FULL": "1",
            "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_PHONE_DISPLAY": "1",
            "ALMA_DEV_SCREEN_LAPTOP": "1",
        ]
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                "-screen.fitPhone", fit ? "YES" : "NO",
                                "-screen.mouseHintSeen", "YES", "-screen.touchHintSeen", "YES"]
        app.launch()
        return app
    }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }

    private func save(_ name: String) {
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        guard let dir else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation
            .write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    private func note(_ line: String) {
        print("lid-bar: \(line)")
        guard let dir else { return }
        let url = URL(fileURLWithPath: dir).appendingPathComponent("lid-bar\(suffix).txt")
        let data = Data((line + "\n").utf8)
        if let h = try? FileHandle(forWritingTo: url) {
            h.seekToEndOfFile(); h.write(data); try? h.close()
        } else {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? data.write(to: url)
        }
    }

    private static func text(_ r: CGRect) -> String {
        String(format: "%.1f,%.1f %.1f×%.1f", r.minX, r.minY, r.width, r.height)
    }

    private func check(fit: Bool) throws {
        let tag = "lid-bar-fit-\(fit ? "on" : "off")"
        let app = launch(fit: fit)
        XCTAssertTrue(app.buttons["laptop.key.1"].waitForExistence(timeout: 30), "\(tag): no laptop keyboard")
        // The stand-in Mac makes its display at the asked shape a beat later.
        sleep(4)
        let window = app.windows.firstMatch.frame

        // The keys, as one frame: the deck's keyboard.
        let keyFrames = app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH 'laptop.key.'"))
            .allElementsBoundByIndex.map(\.frame).filter { $0.width > 0 && $0.height > 0 }
        let keys = keyFrames.dropFirst().reduce(keyFrames.first ?? .zero) { $0.union($1) }
        XCTAssertGreaterThan(keys.height, 100, "\(tag): no keys (\(keys))")
        let padElement = app.otherElements["screen.trackpad"]
        let pad = padElement.exists ? padElement.frame : .zero

        // The bar: one container, at the screen's top edge, every one of
        // its buttons inside it.
        let bar = app.otherElements["screen.topBar"].firstMatch
        XCTAssertTrue(bar.waitForExistence(timeout: 10), "\(tag): no bar in the lid")
        let band = bar.frame
        let buttons = bar.buttons.allElementsBoundByIndex.filter { $0.exists && $0.frame.width > 0 }
        let labels = buttons.map(\.label)
        for want in ["Close", "Hide keys"] {
            XCTAssertTrue(labels.contains(want), "\(tag): \(want) is not in the bar (\(labels))")
        }
        XCTAssertGreaterThanOrEqual(buttons.count, 2, "\(tag): the bar holds \(labels)")
        for b in buttons {
            XCTAssertTrue(band.insetBy(dx: -0.5, dy: -0.5).contains(b.frame), "\(tag): \(b.label) \(b.frame) outside the bar \(band)")
        }
        let status = bar.staticTexts.allElementsBoundByIndex.first { $0.exists && $0.frame.width > 0 }
            ?? bar.otherElements.allElementsBoundByIndex.first { $0.exists && $0.frame.width > 0 && $0.label.contains("×") }
        if let status {
            XCTAssertTrue(band.insetBy(dx: -0.5, dy: -0.5).contains(status.frame), "\(tag): the status \(status.frame) outside the bar \(band)")
        }
        // At the top edge, or under a status bar across the top (an
        // iPhone's; a Duo's status is a corner pill or, simulated, a column).
        XCTAssertTrue(band.minY >= window.minY - 0.5 && band.minY <= window.minY + 70, "\(tag): the bar \(band) is not at the top")
        XCTAssertGreaterThanOrEqual(band.height, 43.5, "\(tag): a band \(band.height) tall")
        // Left group at the left, right group at the right.
        if let close = buttons.first(where: { $0.label == "Close" }), let keysButton = buttons.first(where: { $0.label == "Hide keys" }) {
            XCTAssertLessThan(close.frame.maxX, band.midX, "\(tag): Close \(close.frame) not at the left")
            XCTAssertGreaterThan(keysButton.frame.minX, band.midX, "\(tag): keys \(keysButton.frame) not at the right")
            // The right group ends 20 from the band's end, and 84 more when
            // the band takes the window's top right corner (the Duo's status
            // pill there). Under an iPhone's status bar, or beside the
            // simulated Duo's status column, the corner is free.
            let reserve: CGFloat = window.maxX - band.maxX < 1 && band.minY - window.minY < 1 ? 84 : 0
            XCTAssertEqual(keysButton.frame.maxX, band.maxX - 20 - reserve, accuracy: 1,
                           "\(tag): keys \(keysButton.frame) not at the band's end \(band) (window \(window))")
            XCTAssertEqual(close.frame.minX, band.minX + 20, accuracy: 1, "\(tag): Close \(close.frame) not at the band's start")
            // Centred in the band.
            XCTAssertEqual(close.frame.midY, band.midY, accuracy: 1, "\(tag): Close \(close.frame) off the band's middle \(band)")
        }

        // Nothing on the deck: the bar's buttons are nowhere below the lid.
        for label in ["Close", "Hide keys"] {
            for b in app.buttons.matching(NSPredicate(format: "label == %@", label)).allElementsBoundByIndex where b.isHittable {
                XCTAssertLessThanOrEqual(b.frame.maxY, keys.minY, "\(tag): \(label) \(b.frame) on the deck")
            }
        }

        // The picture: below the band, above the keys, fitting its room.
        let stages = app.otherElements.matching(identifier: "screen.stage").allElementsBoundByIndex
            .filter { $0.frame.width > 0 && $0.frame.height > 0 }
        let stage = try XCTUnwrap(ScreenFill.shown(app, of: stages) ?? stages.min { $0.frame.minY < $1.frame.minY }, "\(tag): no stage")
        let drawn = ScreenFill.room(app, of: stage.frame).flatMap { ScreenFill.drawn(app, in: $0) }
        let picture = drawn ?? stage.frame
        let room = ScreenFill.room(app, around: picture)
        note("\(tag): window \(Self.text(window)) bar \(Self.text(band)) picture \(Self.text(picture))\(drawn == nil ? " (stage box)" : "")"
             + " room \(room.map(Self.text) ?? "none") keys \(Self.text(keys)) pad \(Self.text(pad))")
        note("\(tag): bar buttons " + buttons.map { "\($0.label) \(Self.text($0.frame))" }.joined(separator: "; ")
             + (status.map { "; status \(Self.text($0.frame))" } ?? ""))
        save(tag)
        XCTAssertLessThanOrEqual(band.maxY, picture.minY + 0.5, "\(tag): the bar \(band) over the picture \(picture)")
        XCTAssertFalse(band.insetBy(dx: 0.5, dy: 0.5).intersects(picture), "\(tag): the bar \(band) meets the picture \(picture)")
        XCTAssertLessThanOrEqual(picture.maxY, keys.minY + 1, "\(tag): the picture \(picture) runs into the keys \(keys)")
        if let room {
            note("\(tag): \(ScreenFill.describe(picture, in: room))")
            XCTAssertEqual(room.minY, band.maxY, accuracy: 0.5, "\(tag): the room \(room) doesn't start at the band \(band)")
            ScreenFill.check(picture, in: room, tag, both: fit)
        } else {
            XCTFail("\(tag): no room around \(picture) among \(ScreenFill.all(app))")
        }
    }

    func testLidBarFitOn() throws { try check(fit: true) }
    func testLidBarFitOff() throws { try check(fit: false) }
}
