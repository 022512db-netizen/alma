import XCTest

/// Every switch is green when on, whatever the screen's tint: a bare Toggle
/// under the graphite accent drew an "on" that read as off (the worktree
/// sheet, 2026-12-10). A Toggle in a Menu stays a checkmark item.
/// Shots go to DESIGN_SHOTS_DIR (pass it as TEST_RUNNER_DESIGN_SHOTS_DIR).
@MainActor
final class SwitchesUITests: XCTestCase {
    override func setUp() async throws { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func shot(_ name: String) -> XCUIScreenshot {
        let s = XCUIScreen.main.screenshot()
        if let dir {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? s.pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
        }
        return s
    }

    private func launch(sheet: Bool, dark: Bool) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", dark ? "dark" : "light"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "switches", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SWITCHES_SHEET": sheet ? "1" : "0"]
        app.launch()
        return app
    }

    /// Green pixels along the switch's middle row, over its trailing 120pt
    /// (the element is the whole row on iOS 26; the track sits at its end).
    private func greenPixels(_ sw: XCUIElement, in s: XCUIScreenshot) -> Int? {
        guard let cg = s.image.cgImage, let data = cg.dataProvider?.data, let p = CFDataGetBytePtr(data) else { return nil }
        let scale = CGFloat(cg.width) / s.image.size.width
        let f = sw.frame
        let y = Int(f.midY * scale), bpp = cg.bitsPerPixel / 8
        let bgra = cg.bitmapInfo.contains(.byteOrder32Little)
        var n = 0
        for x in Int(max(f.minX, f.maxX - 120) * scale)..<Int(f.maxX * scale) {
            let o = y * cg.bytesPerRow + x * bpp
            let (r, g, b) = bgra ? (Int(p[o + 2]), Int(p[o + 1]), Int(p[o])) : (Int(p[o]), Int(p[o + 1]), Int(p[o + 2]))
            if g > r + 50 && g > b + 30 { n += 1 }
        }
        return n
    }

    private func assertGreen(_ sw: XCUIElement, _ name: String, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(sw.waitForExistence(timeout: 20), "\(name): no switch", file: file, line: line)
        sleep(1)
        let s = shot(name)
        guard let n = greenPixels(sw, in: s) else { return XCTFail("\(name): no pixels", file: file, line: line) }
        // An on switch's visible track is ≥ 10pt of green beside the knob.
        XCTAssertGreaterThan(n, 20, "\(name): switch is not green (\(n) green pixels)", file: file, line: line)
    }

    func testFormSwitchIsGreenAndMenuToggleStaysACheckmark() {
        for dark in [false, true] {
            let app = launch(sheet: false, dark: dark)
            assertGreen(app.switches["switches.plain"].firstMatch, "form-\(dark ? "dark" : "light")")
            app.buttons["switches.menu"].firstMatch.tap()
            let item = app.buttons["Show Hidden Files"].firstMatch
            XCTAssertTrue(item.waitForExistence(timeout: 5), "the menu's toggle is not a menu item")
            XCTAssertFalse(app.switches["Show Hidden Files"].exists, "the menu's toggle turned into a switch")
            XCTAssertTrue(item.isEnabled, "the menu's toggle is greyed out")
            _ = shot("menu-\(dark ? "dark" : "light")")
            app.terminate()
        }
    }

    func testWorktreeSheetSwitchIsGreen() {
        for dark in [false, true] {
            let app = launch(sheet: true, dark: dark)
            assertGreen(app.switches["New chats get their own worktree"].firstMatch, "worktree-\(dark ? "dark" : "light")")
            app.terminate()
        }
    }
}
