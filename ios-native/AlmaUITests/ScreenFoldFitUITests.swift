import XCTest

/// "Fit to phone screen" on an iPhone Duo, half-folded (the laptop layout)
/// and flat (the picture over a trackpad): the Mac's display is made at the
/// shape of the room the picture has, so the picture fills it to the
/// screen's top edge and both sides. The top bar floats over it: its height
/// is its own padding, not a band of black above the picture (photo,
/// 2026-11-29 16:52; "the top is still not filled", 16:57). Shots and rects
/// go to DESIGN_SHOTS_DIR when it is set.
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
        let picture = stage.frame
        let close = app.buttons["Close"].firstMatch
        let bar = close.exists ? close.frame : .zero
        let keys = folded ? app.buttons["laptop.key.`"].frame : .zero
        let pad = pad(app)
        note("\(tag): window \(Self.text(window)) picture \(Self.text(picture)) top bar button \(Self.text(bar))"
             + (folded ? " keys top \(Int(keys.minY))" : "") + " pad \(pad.map(Self.text) ?? "none")")
        save(tag)
        guard fit else { return }
        // The picture reaches the screen's top edge (under the status bar
        // and the floating top bar) and both its sides.
        XCTAssertEqual(picture.minY, window.minY, accuracy: 1, "\(tag): a band of black above the picture \(picture)")
        XCTAssertEqual(picture.minX, window.minX, accuracy: 1, "\(tag): an edge of black at the left \(picture)")
        XCTAssertEqual(picture.maxX, window.maxX, accuracy: 1, "\(tag): an edge of black at the right \(picture)")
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
