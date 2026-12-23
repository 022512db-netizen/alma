import XCTest

/// The composer's model in a conversation, named in full (X: @iamforu_): a
/// router's long names in the tools row, wrapping when long; where it
/// comes from under the name only when two share it, and for a name its
/// provider lists twice the model's id. PNGs and the button's frame go to
/// DESIGN_SHOTS_DIR, to look over; skipped without it.
final class ComposerModelShotsUITests: XCTestCase {
    override func setUp() { continueAfterFailure = true }

    private var dir: String? { ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] }

    private func open(_ model: String, chinese: Bool = false) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_THREADS_OPEN": "c2", "ALMA_DEV_CONTEXT": "42",
                                 "ALMA_DEV_MODELS_ROUTER": "1", "ALMA_DEV_MODEL": model, "ALMA_DEV_NO_SAFE_MODE": "1"]
        app.launchArguments = chinese ? ["-AppleLanguages", "(zh-Hans)", "-appearance", "dark"] : ["-AppleLanguages", "(en)"]
        app.launch()
        return app
    }

    private func shoot(_ name: String, _ model: String, label: String, chinese: Bool = false) {
        let app = open(model, chinese: chinese)
        let button = app.buttons["composerModel"]
        XCTAssertTrue(button.waitForExistence(timeout: 30), name)
        sleep(2)
        if !chinese { XCTAssertEqual(button.label, "Model, \(label)", name) }
        let more = app.buttons["composerMore"], context = app.buttons["composerContext"]
        let line = more.exists ? (abs(button.frame.midY - more.frame.midY) <= 6 ? "in the row" : "off the row") : "?"
        XCTAssertEqual(line, "in the row", name)
        XCTAssertGreaterThanOrEqual(button.frame.minX, more.frame.maxX, "\(name): over More")
        if context.exists { XCTAssertLessThanOrEqual(button.frame.maxX, context.frame.minX + 1, "\(name): under the context ring") }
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
        shoot("deepseek-exp", "magpie:siliconflow/deepseek-ai/DeepSeek-V3.2-Exp", label: "deepseek-ai/DeepSeek-V3.2-Exp")
        shoot("sonnet", "magpie:openrouter/anthropic/claude-sonnet-4.5", label: "anthropic/claude-sonnet-4.5")
        shoot("flash-sf", "magpie:siliconflow/deepseek-v4-flash", label: "DeepSeek V4 Flash, SiliconFlow (Pro, long context)")
        shoot("kimi-twin", "magpie:openrouter/kimi-k2.6", label: "Kimi K2.6, openrouter/kimi-k2.6")
        shoot("opus", "anthropic:claude-opus-5-5", label: "Claude Opus 5.5")
        shoot("gemini-group", "magpie:auto/gemini-4-neon", label: "Gemini 4 Neon")
    }

    /// The owner's own screen (12-23): GPT-6.3 Astra from a routing group,
    /// in Chinese and dark. It stood on a line of its own over the tools.
    func testRoutingGroupModelStaysInTheRow() throws {
        try XCTSkipIf(dir == nil, "DESIGN_SHOTS_DIR not set")
        shoot("astra-group", "magpie:auto/gpt-6.3-astra", label: "GPT-6.3 Astra")
        shoot("astra-group-zh", "magpie:auto/gpt-6.3-astra", label: "GPT-6.3 Astra", chinese: true)
    }
}
