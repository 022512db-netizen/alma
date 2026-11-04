import XCTest
@testable import Alma

/// The Claude Code model picker, for sessions routed to another provider (Discord: caleas_).
final class HerdrAgentSettingsTests: XCTestCase {
    private func names(_ s: HerdrAgentSettings) -> [String] { s.modelChoices.map(\.name) }
    private func checked(_ s: HerdrAgentSettings) -> [String] { s.modelChoices.filter(\.checked).map(\.name) }

    func testAMacThatSendsNoConfigShowsTheFourAliases() {
        let s = HerdrAgentSettings(["model": "claude-opus-5-5", "effort": "high"])
        XCTAssertEqual(names(s), ["Fable", "Opus 5.5", "Sonnet", "Haiku"])
        XCTAssertEqual(checked(s), ["Opus 5.5"])
        XCTAssertEqual(s.modelChoices.map(\.argument), ["fable", "opus", "sonnet", "haiku"])
    }

    func testAnotherProvidersModelIsShownChecked() {
        let s = HerdrAgentSettings(["model": "glm-4.6"])
        XCTAssertEqual(names(s), ["Fable", "Opus", "Sonnet", "Haiku", "glm-4.6"])
        XCTAssertEqual(checked(s), ["glm-4.6"])
        XCTAssertEqual(s.modelChoices.last?.argument, "glm-4.6")
    }

    func testAliasesAreNamedWithWhatTheyRun() {
        let s = HerdrAgentSettings(["model": "glm-4.6", "models": ["aliases": ["sonnet": "glm-4.6", "haiku": "glm-4.5-air"], "configured": ["kimi-k2", "GLM-4.6"]]])
        XCTAssertEqual(names(s), ["Fable", "Opus", "Sonnet → glm-4.6", "Haiku → glm-4.5-air", "kimi-k2"])
        XCTAssertEqual(checked(s), ["Sonnet → glm-4.6"])
        let sonnet = s.modelChoices[2]
        XCTAssertEqual(sonnet.argument, "sonnet")
        XCTAssertEqual(sonnet.assumed, "glm-4.6")
    }

    func testAConfiguredModelInUseIsTheCheckedOne() {
        let s = HerdrAgentSettings(["model": "kimi-k2", "models": ["aliases": [:], "configured": ["kimi-k2"]]])
        XCTAssertEqual(names(s), ["Fable", "Opus", "Sonnet", "Haiku", "kimi-k2"])
        XCTAssertEqual(checked(s), ["kimi-k2"])
    }

    func testAMappedAliasIsNotCheckedByItsFamilyName() {
        // The transcript still names Claude's Sonnet, while the alias now runs GLM.
        let s = HerdrAgentSettings(["model": "claude-sonnet-4-5", "models": ["aliases": ["sonnet": "glm-4.6"]]])
        XCTAssertEqual(checked(s), ["Sonnet 4.5"])
        XCTAssertEqual(names(s).last, "Sonnet 4.5")
    }

    func testBeforeAnyReplyTheStartModelIsInUse() {
        let s = HerdrAgentSettings(["model": .null, "models": ["aliases": [:], "configured": ["deepseek-chat"], "default": "deepseek-chat"]])
        XCTAssertEqual(checked(s), ["deepseek-chat"])
    }

    func testCustomModelIDs() {
        XCTAssertEqual(HerdrAgentSettings.customModel("  glm-4.6\n"), "glm-4.6")
        XCTAssertNil(HerdrAgentSettings.customModel("   "))
        XCTAssertNil(HerdrAgentSettings.customModel("glm 4.6"))
    }
}
