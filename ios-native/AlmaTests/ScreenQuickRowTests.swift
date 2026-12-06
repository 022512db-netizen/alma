import XCTest
@testable import Alma

/// The full-screen row's keys for the app in front, and which end of the
/// picture shows above the keyboard as it comes up.
final class ScreenQuickRowTests: XCTestCase {
    func testTheAppInFrontPicksTheKeys() {
        XCTAssertEqual(ScreenQuickContext.of(bundleId: "com.google.Chrome", app: "Google Chrome"), .browser)
        XCTAssertEqual(ScreenQuickContext.of(bundleId: "com.apple.Safari", app: "Safari"), .browser)
        XCTAssertEqual(ScreenQuickContext.of(bundleId: nil, app: "Arc"), .browser)
        XCTAssertEqual(ScreenQuickContext.of(bundleId: "com.mitchellh.ghostty", app: "Ghostty"), .terminal)
        XCTAssertEqual(ScreenQuickContext.of(bundleId: "com.apple.Terminal", app: "Terminal"), .terminal)
        XCTAssertEqual(ScreenQuickContext.of(bundleId: "com.openai.chat", app: "ChatGPT"), .other)

        let browser = ScreenQuickKeys.groups(.browser, windows: false).flatMap { $0 }.map(\.key)
        XCTAssertEqual(Array(browser.prefix(2)), ["cmd+[", "cmd+]"], "back and forward first")
        XCTAssertTrue(ScreenQuickKeys.groups(.terminal, windows: false).flatMap { $0 }.map(\.key).contains("ctrl+c"))
        XCTAssertTrue(ScreenQuickKeys.groups(.other, windows: false).flatMap { $0 }.map(\.key).contains("cmd+z"))
        // A Windows computer has no ⌘[ for back: its browser gets the everyday keys.
        XCTAssertEqual(ScreenQuickKeys.groups(.browser, windows: true), ScreenQuickKeys.groups(.other, windows: true))
    }

    func testTheKeyboardShowsTheEndTheClickWasIn() {
        // A 1000-point picture with 600 of it in sight above the keyboard.
        XCTAssertTrue(ScreenStage.showsBottom(clickY: nil, picture: 1000, seen: 600), "no click: the bottom, where a chat's field is")
        XCTAssertTrue(ScreenStage.showsBottom(clickY: 0.95, picture: 1000, seen: 600), "a field at the bottom")
        XCTAssertFalse(ScreenStage.showsBottom(clickY: 0.1, picture: 1000, seen: 600), "a field up top stays in sight")
        XCTAssertTrue(ScreenStage.showsBottom(clickY: 0.59, picture: 1000, seen: 600), "just above the keyboard's edge: the bottom")
    }
}
