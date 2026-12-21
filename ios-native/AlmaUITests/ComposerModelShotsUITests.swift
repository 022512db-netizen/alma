import XCTest

/// The composer's model in a conversation, named in full (X: @iamforu_): a
/// router's long names on a line of their own above the tools row, where
/// it comes from under the name, and a name its provider lists twice with
/// the model's id. PNGs and the button's frame go to DESIGN_SHOTS_DIR, to
/// look over; skipped without it.
final class ComposerModelShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func open(_ model: String) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_THREADS_OPEN": "c2", "ALMA_DEV_CONTEXT": "42",
                                 "ALMA_DEV_MODELS_ROUTER": "1", "ALMA_DEV_MODEL": model, "ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launchArguments = ["-AppleLanguages", "(en)"]
        app.launch()
        return app
    }

    private func shoot(_ name: String, _ model: String, label: String) {
        let app = open(model)
        let button = app.buttons["composerModel"]
        XCTAssertTrue(button.waitForExistence(timeout: 30), name)
        sleep(2)
        XCTAssertEqual(button.label, "Model, \(label)", name)
        let more = app.buttons["composerMore"]
        let line = more.exists ? (button.frame.maxY <= more.frame.minY + 1 ? "own line" : "in the row") : "?"
        let note = "\(name): \(button.frame) \(line)"
        print(note)
        guard let dir else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
        let url = URL(fileURLWithPath: dir).appendingPathComponent("frames.txt")
        let old = (try? String(contentsOf: url, encoding: .utf8)) ?? ""
        try? (old + note + "\n").write(to: url, atomically: true, encoding: .utf8)
    }

    func testModelNamedInFull() throws {
        try XCTSkipIf(dir == nil, "DESIGN_SHOTS_DIR not set")
        shoot("deepseek-exp", "magpie:siliconflow/deepseek-ai/DeepSeek-V3.2-Exp", label: "deepseek-ai/DeepSeek-V3.2-Exp, SiliconFlow")
        shoot("sonnet", "magpie:openrouter/anthropic/claude-sonnet-4.5", label: "anthropic/claude-sonnet-4.5")
        shoot("flash-sf", "magpie:siliconflow/deepseek-v4-flash", label: "DeepSeek V4 Flash, SiliconFlow (Pro, long context)")
        shoot("kimi-twin", "magpie:openrouter/kimi-k2.6", label: "Kimi K2.6, openrouter/kimi-k2.6")
        shoot("opus", "anthropic:claude-opus-5-5", label: "Claude Opus 5.5")
    }
}
