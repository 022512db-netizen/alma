import XCTest

/// Settings → Appearance (System / Light / Dark) against the OS in light
/// and in dark (X: hiQianFan: "System" settled on whichever scheme was
/// picked last instead of the phone's). Reads DevAppearanceSurface's
/// probes: what the open Settings sheet, the screen behind it, the window
/// and the keyboard resolved to. Screenshots go to DESIGN_SHOTS_DIR.
final class AppearanceUITests: XCTestCase {
    private var app: XCUIApplication!
    private var shot = 0

    override func setUp() {
        continueAfterFailure = true
    }


    private func save(_ name: String) {
        shot += 1
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        let file = String(format: "%@-%02d-%@.png", name.components(separatedBy: "|")[0], shot, name.components(separatedBy: "|").dropFirst().joined())
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent(file))
    }

    private func launch(saved: String?, sheet: Bool = true) {
        app = XCUIApplication()
        var env = ["ALMA_DEV_SCREEN": "appearance", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_APPEARANCE_SHEET": sheet ? "1" : "0"]
        if let saved { env["ALMA_DEV_APPEARANCE"] = saved }
        app.launchEnvironment = env
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        if sheet { XCTAssertTrue(probe("sheet").waitForExistence(timeout: 20), "no Settings sheet") }
    }

    private func probe(_ name: String) -> XCUIElement { app.descendants(matching: .any)["probe.\(name)"] }

    private func value(_ name: String) -> String { (probe(name).value as? String) ?? "" }

    /// "dark window=dark behind=dark scene=dark kb=… | …" → the field.
    private func field(_ v: String, _ key: String?) -> String {
        let head = v.components(separatedBy: " | ")[0].split(separator: " ").map(String.init)
        guard let key else { return head.first ?? "" }
        return head.first { $0.hasPrefix(key + "=") }.map { String($0.dropFirst(key.count + 1)) } ?? ""
    }

    /// Waits up to 3 s for every listed part of `probe` to read `want`.
    private func expect(_ want: String, probe name: String, parts: [String?], _ step: String, file: StaticString = #filePath, line: UInt = #line) {
        let deadline = Date().addingTimeInterval(3)
        var v = value(name)
        while Date() < deadline {
            v = value(name)
            if parts.allSatisfy({ field(v, $0) == want }) { break }
            usleep(150_000)
        }
        print("APPEARANCE \(step): want \(want) got \(v)")
        save(step)
        for p in parts where field(v, p) != want {
            XCTFail("\(step): \(p ?? "sheet") is \(field(v, p)), want \(want) — \(v)", file: file, line: line)
        }
    }

    private func expectSheet(_ want: String, _ step: String, file: StaticString = #filePath, line: UInt = #line) {
        expect(want, probe: "sheet", parts: [nil, "window", "behind"], step, file: file, line: line)
    }

    private func pick(_ label: String) {
        let seg = app.segmentedControls.firstMatch
        for _ in 0..<8 where !(seg.exists && seg.isHittable) { app.swipeUp() }
        seg.buttons[label].tap()
    }

    private var osAsks = 0

    /// The simulator's own appearance. XCUIDevice.appearance doesn't move
    /// an iOS 27 simulator, so the runner script watches APPEARANCE_REQ_DIR
    /// and answers with `simctl ui <udid> appearance`.
    private func os(_ dark: Bool) {
        guard let dir = ProcessInfo.processInfo.environment["APPEARANCE_REQ_DIR"] else {
            XCUIDevice.shared.appearance = dark ? .dark : .light
            sleep(1)
            return
        }
        osAsks += 1
        let token = "\(dark ? "dark" : "light"):\(osAsks)"
        let done = URL(fileURLWithPath: dir).appendingPathComponent("done")
        try? token.write(to: URL(fileURLWithPath: dir).appendingPathComponent("want"), atomically: true, encoding: .utf8)
        let deadline = Date().addingTimeInterval(20)
        while Date() < deadline, (try? String(contentsOf: done, encoding: .utf8))?.trimmingCharacters(in: .whitespacesAndNewlines) != token {
            usleep(200_000)
        }
        XCTAssertEqual((try? String(contentsOf: done, encoding: .utf8))?.trimmingCharacters(in: .whitespacesAndNewlines), token, "simctl never set the appearance")
        sleep(1)
    }

    private static func word(_ dark: Bool) -> String { dark ? "dark" : "light" }

    /// Flip the picker with the Settings sheet open; "System" must land on
    /// the OS's scheme every time, whatever came before it.
    private func runFlips(osDark: Bool) {
        let o = Self.word(osDark), other = Self.word(!osDark)
        let tag = "os-\(o)"
        os(osDark)
        launch(saved: "system")
        expectSheet(o, "\(tag)|start-system")
        for (label, want) in [("Light", "light"), ("System", o), ("Dark", "dark"), ("System", o),
                              ("Light", "light"), ("System", o), ("Dark", "dark"), ("System", o)] {
            pick(label)
            expectSheet(want, "\(tag)|pick-\(label)")
        }
        // The OS changes while the app follows it.
        os(!osDark)
        expectSheet(other, "\(tag)|os-flip-on-system")
        os(osDark)
        expectSheet(o, "\(tag)|os-back-on-system")
        // A fixed choice ignores the OS.
        pick(osDark ? "Light" : "Dark")
        os(!osDark)
        expectSheet(osDark ? "light" : "dark", "\(tag)|fixed-os-flip")
        os(osDark)
        expectSheet(osDark ? "light" : "dark", "\(tag)|fixed-os-back")
        pick("System")
        expectSheet(o, "\(tag)|system-after-fixed")
        // A sheet opened later, after System came back from a fixed scheme.
        pick(osDark ? "Light" : "Dark")
        pick("System")
        app.buttons["Done"].firstMatch.tap()
        XCTAssertTrue(probe("sheet").waitForNonExistence(timeout: 5))
        app.buttons["Open Settings"].tap()
        XCTAssertTrue(probe("sheet").waitForExistence(timeout: 5))
        expectSheet(o, "\(tag)|reopened-system")
        // The keyboard.
        app.buttons["Done"].firstMatch.tap()
        XCTAssertTrue(probe("sheet").waitForNonExistence(timeout: 5))
        app.textFields["appearance.field"].tap()
        sleep(1)
        expect(o, probe: "root", parts: [nil, "window", "kb"], "\(tag)|keyboard-system")
        app.terminate()
    }

    func testSystemFollowsDarkOS() { runFlips(osDark: true) }

    func testSystemFollowsLightOS() { runFlips(osDark: false) }

    /// Each saved value on a fresh launch, with the OS on the other side.
    func testRelaunchWithEachSavedValue() {
        for osDark in [true, false] {
            os(osDark)
            let o = Self.word(osDark)
            for (saved, want) in [("light", "light"), ("dark", "dark"), ("system", o)] {
                launch(saved: saved)
                expectSheet(want, "relaunch-os-\(o)|saved-\(saved)")
                app.terminate()
            }
            // Picked in the app, then relaunched with nothing preset.
            launch(saved: "system")
            pick(osDark ? "Light" : "Dark")
            pick("System")
            app.terminate()
            launch(saved: nil)
            expectSheet(o, "relaunch-os-\(o)|picked-system")
            app.terminate()
        }
    }
}
