import XCTest

/// A tap just off a key in the strip still lands on it: the keys take
/// touches to 44pt tall (X: "很多按钮有点小了，手指大按不到"). What is drawn
/// doesn't move; with DESIGN_SHOTS_DIR the strip is saved to compare
/// against a build without the slop.
final class HerdrHitTargetUITests: XCTestCase {
    func testTapsJustOffSmallControlsLand() throws {
        let env = ProcessInfo.processInfo.environment
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "herdr", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_OPEN": "p1"]
        app.launch()
        let showKeys = app.buttons.matching(NSPredicate(format: "label IN {'Show keys', '显示按键'}")).firstMatch
        XCTAssertTrue(showKeys.waitForExistence(timeout: 30))
        let expect = env["EXPECT_SLOP"] == "1"

        showKeys.tap()
        let hideKeys = app.buttons.matching(NSPredicate(format: "label IN {'Hide keys', '隐藏按键'}")).firstMatch
        XCTAssertTrue(hideKeys.waitForExistence(timeout: 3))
        let ctrl = app.buttons.matching(NSPredicate(format: "label IN {'Control', '控制'}")).firstMatch
        XCTAssertTrue(ctrl.waitForExistence(timeout: 5))
        sleep(1)
        if let dir = env["DESIGN_SHOTS_DIR"] {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("strip\(env["DESIGN_SHOTS_SUFFIX"] ?? "").png"))
        }
        guard expect else { return }
        XCTAssertGreaterThanOrEqual(ctrl.frame.height, 43.5, "the key's touch area is under 44pt")

        // 2pt inside the touch area's top, 5pt above the drawn capsule.
        let c = ctrl.frame
        app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: c.midX, dy: c.minY + 2)).tap()
        XCTAssertTrue(["On", "开"].contains(ctrl.value as? String ?? ""), "a tap just above ⌃ was lost")
        // And just under it, back off (arming raised the keyboard: the
        // strip has moved up with the composer).
        sleep(1)
        let c2 = ctrl.frame
        app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: c2.midX, dy: c2.maxY - 2)).tap()
        XCTAssertTrue(["Off", "关"].contains(ctrl.value as? String ?? ""), "a tap just under ⌃ was lost")
    }
}
