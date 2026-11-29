import XCTest

/// Code that is wholly an address opens (ALMA_DEV_SCREEN=herdr,
/// ALMA_DEV_HERDR_CODEURL=1): in an agent's answer and in a command's
/// output, still drawn as code; code with more in it stays code. A tap on
/// a LAN address opens it in Safari. PNGs go to DESIGN_SHOTS_DIR.
final class HerdrCodeURLUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    func testCodeAddressesOpen() throws {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p3", "ALMA_DEV_HERDR_CODEURL": "1"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()

        let lan = app.links["my.local:8788"].firstMatch
        XCTAssertTrue(lan.waitForExistence(timeout: 30), "my.local:8788 in code is a link")
        for label in ["http://10.0.0.111:8788/", "http://my.local:8788/", "localhost:3000"] {
            XCTAssertTrue(app.links[label].firstMatch.exists, "\(label) in code is a link")
        }
        for label in ["curl http://x", "~/path/to/file", "*:8788", "0.0.0.0:8788", "app.py:3"] {
            XCTAssertFalse(app.links[label].exists, "\(label) stays code")
        }
        sleep(1)
        shot("herdr-codeurl-1-answer")

        // A tap on the LAN address opens Safari at it.
        lan.tap()
        let safari = XCUIApplication(bundleIdentifier: "com.apple.mobilesafari")
        XCTAssertTrue(safari.wait(for: .runningForeground, timeout: 30), "Safari didn't open the address")
        sleep(3)
        shot("herdr-codeurl-3-safari")
        let address = safari.descendants(matching: .any).matching(NSPredicate(format: "value CONTAINS 'my.local'")).firstMatch
        XCTAssertTrue(address.waitForExistence(timeout: 10), "Safari isn't at my.local:8788")
        safari.terminate()
        app.activate()
        XCTAssertTrue(lan.waitForExistence(timeout: 10))

        // The command's output, opened: its addresses are links too.
        let steps = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Ran '")).firstMatch
        XCTAssertTrue(steps.waitForExistence(timeout: 5))
        steps.tap()
        let card = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Bash' OR label CONTAINS 'pnpm dev'")).firstMatch
        XCTAssertTrue(card.waitForExistence(timeout: 5))
        card.tap()
        XCTAssertTrue(app.links["http://localhost:8788/"].firstMatch.waitForExistence(timeout: 5), "the output's address is a link")
        sleep(1)
        shot("herdr-codeurl-2-output")
        XCTAssertFalse(app.links["~/logs/yield.log"].exists, "a path in output stays text")

    }
}
