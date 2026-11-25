import XCTest

/// The header's title capsule beside its circle buttons (one height, one
/// line), and the capsule held down, lifted for its menu, which must not
/// lose its top and bottom. PNGs and the elements' frames (`frames.txt`)
/// go to DESIGN_SHOTS_DIR, to look over; skipped without it. The frames
/// alone can't settle the heights: a toolbar button's accessibility frame
/// is its label, not the glass drawn around it.
final class HeaderCapsuleShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }
    override func tearDown() { XCUIDevice.shared.orientation = .portrait }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }
    private var suffix: String { ProcessInfo.processInfo.environment["DESIGN_SHOTS_SUFFIX"] ?? "" }

    private func shot(_ name: String) {
        guard let dir else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation
            .write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name)\(suffix).png"))
    }

    private func note(_ line: String) {
        guard let dir else { return }
        let url = URL(fileURLWithPath: dir).appendingPathComponent("frames\(suffix).txt")
        let old = (try? String(contentsOf: url, encoding: .utf8)) ?? ""
        try? (old + line + "\n").write(to: url, atomically: true, encoding: .utf8)
    }

    /// The bar's widest button is the title capsule.
    private func capsule(_ app: XCUIApplication) -> XCUIElement {
        let bar = app.navigationBars.firstMatch
        XCTAssertTrue(bar.waitForExistence(timeout: 30))
        var best: XCUIElement?
        for b in bar.buttons.allElementsBoundByIndex where b.frame.width > (best?.frame.width ?? 0) { best = b }
        return best ?? bar.buttons.firstMatch
    }

    private func check(_ app: XCUIApplication, _ name: String, circle: XCUIElement) {
        let cap = capsule(app)
        XCTAssertTrue(circle.waitForExistence(timeout: 10))
        note("\(name): capsule \(cap.frame) circle \(circle.frame)")
        shot("\(name)-rest")
    }

    func testChatHeader() throws {
        try XCTSkipIf(dir == nil, "DESIGN_SHOTS_DIR not set")
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "design", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_DESIGN_IDLE": "1", "ALMA_DEV_DESIGN_LONG": "12"]
        app.launch()
        sleep(3)
        let circle = app.navigationBars.firstMatch.buttons.matching(NSPredicate(format: "label IN {'Workspace', '工作区'}")).firstMatch
        check(app, "chat", circle: circle)
        capsule(app).press(forDuration: 1.2)
        sleep(1)
        shot("chat-held")
    }

    func testHerdrHeader() throws {
        try XCTSkipIf(dir == nil, "DESIGN_SHOTS_DIR not set")
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1"]
        app.launch()
        sleep(4)
        let bar = app.navigationBars.firstMatch
        XCTAssertTrue(bar.waitForExistence(timeout: 30))
        // Back sits left of the capsule.
        check(app, "herdr", circle: bar.buttons.element(boundBy: 0))
        capsule(app).tap()
        sleep(1)
        shot("herdr-menu")
    }

    /// The bar stood up along the right edge (iPhone Duo), stood in for by
    /// a phone turned sideways: the title is alone in the top strip, and
    /// its glass must keep its rounded top and bottom there, at the top of
    /// the conversation and at its foot.
    func testHerdrHeaderRail() throws {
        try XCTSkipIf(dir == nil, "DESIGN_SHOTS_DIR not set")
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1",
                                 "ALMA_DEV_RAIL": "1"]
        // The Duo's title strip clips the slot (~33pt); the simulator's
        // doesn't, so DESIGN_BAR_CLIP stands it in (and _NOFIT shows the
        // glass as it was, unfitted).
        let env = ProcessInfo.processInfo.environment
        if let clip = env["DESIGN_BAR_CLIP"], !clip.isEmpty { app.launchEnvironment["ALMA_DEV_BAR_CLIP"] = clip }
        if env["DESIGN_BAR_CLIP_NOFIT"]?.isEmpty == false { app.launchEnvironment["ALMA_DEV_BAR_CLIP_NOFIT"] = "1" }
        XCUIDevice.shared.orientation = .landscapeLeft
        app.launch()
        sleep(5)
        note("rail: capsule \(capsule(app).frame) window \(app.windows.firstMatch.frame)")
        shot("herdr-rail-rest")
        let list = app.scrollViews.firstMatch.exists ? app.scrollViews.firstMatch : app.collectionViews.firstMatch
        list.swipeDown(velocity: .fast); list.swipeDown(velocity: .fast)
        sleep(2)
        shot("herdr-rail-top")
        list.swipeUp(velocity: .fast); list.swipeUp(velocity: .fast); list.swipeUp(velocity: .fast)
        sleep(2)
        shot("herdr-rail-bottom")
    }
}
