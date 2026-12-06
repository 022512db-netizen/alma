import XCTest

/// "Fit to phone screen" on an iPhone Duo, half-folded (the laptop layout)
/// and flat (the picture over a trackpad): the Mac's display is made at the
/// shape of the room the picture has, so the picture fills it from the top
/// bar's bottom edge and both sides: no black between the bar and the
/// picture ("the top is still not filled", 2026-11-29 16:57), and never a
/// point of the picture under the bar (the bar over Chrome's tabs, 21:45).
/// Shots and rects go to DESIGN_SHOTS_DIR when it is set.
@MainActor
final class ScreenFoldFitUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private func launch(folded: Bool, fit: Bool) -> XCUIApplication {
        let app = XCUIApplication()
        var env = [
            "ALMA_DEV_SCREEN_MOUSE": "cursor", "ALMA_DEV_SCREEN_FULL": "1",
            "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_PHONE_DISPLAY": "1",
        ]
        if folded { env["ALMA_DEV_SCREEN_LAPTOP"] = "1" }
        app.launchEnvironment = env
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US",
                                "-screen.keysShown", "YES", "-screen.fitPhone", fit ? "YES" : "NO",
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
        print("fold-fit: \(line)")
        guard let dir else { return }
        let url = URL(fileURLWithPath: dir).appendingPathComponent("rects\(suffix).txt")
        let data = Data((line + "\n").utf8)
        if let h = try? FileHandle(forWritingTo: url) {
            h.seekToEndOfFile(); h.write(data); try? h.close()
        } else {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? data.write(to: url)
        }
    }

    private static func text(_ r: CGRect) -> String {
        String(format: "%.0f,%.0f %.0f×%.0f", r.minX, r.minY, r.width, r.height)
    }

    /// The stage in front: the laptop's lid (the top one) when folded, the
    /// page's otherwise (the page under the cover keeps its own).
    private func stage(_ app: XCUIApplication, folded: Bool) -> XCUIElement? {
        let stages = app.otherElements.matching(identifier: "screen.stage")
        XCTAssertTrue(stages.firstMatch.waitForExistence(timeout: 30), "no stage")
        let all = stages.allElementsBoundByIndex.filter { $0.frame.width > 0 && $0.frame.height > 0 }
        if let shown = ScreenFill.shown(app, of: all) { return shown }
        if folded { return all.min { $0.frame.minY < $1.frame.minY } }
        return all.last { $0.isHittable } ?? all.last
    }

    private func pad(_ app: XCUIApplication) -> CGRect? {
        app.otherElements.matching(identifier: "screen.trackpad").allElementsBoundByIndex
            .filter { $0.exists && $0.frame.height > 0 && $0.frame.width > 0 }.last?.frame
    }

    private func check(folded: Bool, fit: Bool) {
        let tag = "\(folded ? "folded" : "flat")-fit-\(fit ? "on" : "off")"
        let app = launch(folded: folded, fit: fit)
        if folded {
            XCTAssertTrue(app.buttons["laptop.key.1"].waitForExistence(timeout: 30), "\(tag): no laptop keyboard")
        }
        guard stage(app, folded: folded) != nil else { return }
        // The stand-in Mac makes its display at the asked shape a beat later.
        sleep(4)
        guard let stage = stage(app, folded: folded) else { return }
        let window = app.windows.firstMatch.frame
        // What is drawn, when the shot shows it (the lid's scale isn't in
        // the stage's frame); the stage's box otherwise.
        let drawn = ScreenFill.room(app, of: stage.frame).flatMap { ScreenFill.drawn(app, in: $0) }
        let picture = drawn ?? stage.frame
        // Folded with room beside the trackpad, the bar is on the deck
        // (Close beside the pad) and the lid has no band over it.
        // Flat, the bar waits behind its handle and the picture has the
        // screen from its top (Yosei's full screen, 2026-12-06).
        let topBar = app.otherElements["screen.topBar"].firstMatch
        let onDeck = folded && !topBar.waitForExistence(timeout: 5)
        if folded, !onDeck { XCTAssertTrue(topBar.waitForExistence(timeout: 10), "\(tag): no top bar") }
        if !folded { XCTAssertFalse(topBar.exists, "\(tag): the bar is down over the picture at rest") }
        let bar = onDeck || !folded ? CGRect(x: window.minX, y: window.minY, width: window.width, height: 0) : topBar.frame
        if onDeck {
            let close = app.buttons.matching(NSPredicate(format: "label == 'Close'"))
                .allElementsBoundByIndex.first { $0.isHittable }
            XCTAssertNotNil(close, "\(tag): no top bar and no Close on the deck")
            if let close { XCTAssertGreaterThanOrEqual(close.frame.minY, picture.maxY - 1, "\(tag): Close \(close.frame) over the picture \(picture)") }
        }
        let keys = folded ? app.buttons["laptop.key.`"].frame : .zero
        let pad = pad(app)
        note("\(tag): window \(Self.text(window)) picture \(Self.text(picture))\(drawn == nil ? " (stage box)" : " (drawn; stage box \(Self.text(stage.frame)))") top bar \(onDeck ? "on the deck" : Self.text(bar))"
             + (folded ? " keys top \(Int(keys.minY))" : "") + " pad \(pad.map(Self.text) ?? "none")")
        save(tag)
        // The picture fills the room the bars leave (the lid down to the
        // hinge, folded): one side edge to edge, the other's black even.
        let room = ScreenFill.room(app, around: picture)
        if let room {
            note("\(tag): \(ScreenFill.describe(picture, in: room))")
            XCTAssertGreaterThanOrEqual(room.minY, bar.maxY - 0.5, "\(tag): the room \(room) under the top bar \(bar)")
            ScreenFill.check(picture, in: room, tag, both: fit)
        } else {
            XCTFail("\(tag): no room around \(picture) among \(ScreenFill.all(app)); stages \(ScreenFill.stages(app))")
        }
        // Two bands, the bar's above the picture's, fit or not.
        XCTAssertLessThanOrEqual(bar.maxY, picture.minY + 0.5, "\(tag): the top bar \(bar) over the picture \(picture)")
        XCTAssertLessThanOrEqual(bar.minY - window.minY, 70, "\(tag): the top bar \(bar) not at the top of \(window)")
        guard fit else { return }
        // The picture starts right at the bar's band (the capsule and the
        // band's 6-point bottom margin) and reaches both sides of its room
        // (folded, the Duo's status column keeps the lid off the right edge).
        if let room, onDeck || !folded {
            XCTAssertEqual(picture.minY, room.minY, accuracy: 1, "\(tag): black above the picture \(picture) in \(room)")
        } else {
            XCTAssertLessThanOrEqual(picture.minY - bar.maxY, 7, "\(tag): a band of black between the bar \(bar) and the picture \(picture)")
        }
        let sides = room ?? window
        XCTAssertEqual(picture.minX, sides.minX, accuracy: 1, "\(tag): an edge of black at the left \(picture) in \(sides)")
        XCTAssertEqual(picture.maxX, sides.maxX, accuracy: 1, "\(tag): an edge of black at the right \(picture) in \(sides)")
        if folded {
            // Down to the hinge, clear of the keys.
            XCTAssertLessThanOrEqual(picture.maxY, keys.minY + 1, "\(tag): the picture runs into the keys")
            XCTAssertGreaterThan(picture.maxY, window.midY - 30, "\(tag): the picture stops short of the hinge \(picture)")
        } else if let pad {
            // The pad starts where the picture ends, one gap below.
            XCTAssertEqual(pad.minY - picture.maxY, 12, accuracy: 1, "\(tag): picture \(picture) pad \(pad)")
            XCTAssertGreaterThanOrEqual(pad.height, 140, "\(tag): a sliver of a pad \(pad)")
        }
    }

    func testFoldedFitOn() { check(folded: true, fit: true) }
    func testFoldedFitOff() { check(folded: true, fit: false) }
    func testFlatFitOn() { check(folded: false, fit: true) }
    func testFlatFitOff() { check(folded: false, fit: false) }
}
