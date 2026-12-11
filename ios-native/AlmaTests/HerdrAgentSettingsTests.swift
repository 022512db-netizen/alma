import XCTest
@testable import Alma

/// A running Claude Code chat's model and level chips (AgentPickerState.running),
/// for sessions routed to another provider too (Discord: caleas_).
final class HerdrAgentSettingsTests: XCTestCase {
    private let launch = AgentLaunch(models: [AgentLaunchModel(id: "opus", label: "Opus"), AgentLaunchModel(id: "sonnet", label: "Sonnet"),
                                              AgentLaunchModel(id: "haiku", label: "Haiku", efforts: []), AgentLaunchModel(id: "fable", label: "Fable"),
                                              AgentLaunchModel(id: "opusplan", label: "Opus Plan Mode"), AgentLaunchModel(id: "opus[1m]", label: "Opus (1M context)")],
                                     efforts: ["low", "medium", "high", "xhigh", "max"],
                                     modelArgs: ["--model", "{model}"], effortArgs: ["--effort", "{effort}"],
                                     current: .init(model: "sonnet", effort: "medium"))

    /// The simulator may run in another language.
    private func L(_ s: String.LocalizationValue) -> String { String(localized: s) }

    private func state(_ j: JSONValue?, _ l: AgentLaunch? = nil) -> AgentPickerState { .running(HerdrAgentSettings(j), launch: l) }
    private func names(_ s: AgentPickerState) -> [String] { s.launch.models.map(\.name) }

    func testAMacThatListsNoModelsShowsTheFourAliases() {
        let s = state(["model": "claude-opus-5-5", "effort": "high"])
        XCTAssertEqual(s.launch.models.map(\.id), ["fable", "opus", "sonnet", "haiku"])
        XCTAssertEqual(s.model, "opus", "checked by its family")
        XCTAssertNil(s.unlisted)
        XCTAssertEqual(s.modelName, "Opus 5.5")
        XCTAssertEqual(s.effort, "high")
        XCTAssertEqual(s.effortName, L("High"))
        XCTAssertEqual(s.efforts, ["low", "medium", "high", "xhigh", "max"])
        XCTAssertTrue(s.modelSet)
        XCTAssertFalse(s.offersDefault, "/model default is the account's model, not what the session started on")
        XCTAssertFalse(s.stale)
    }

    func testTheHostsListIsTheNewChatsList() {
        let s = state(["model": "claude-opus-5-5[1m]"], launch)
        XCTAssertEqual(s.launch.models.map(\.id), launch.models.map(\.id))
        XCTAssertEqual(s.model, "opus[1m]")
        XCTAssertEqual(s.modelName, "Opus 5.5 (1M)")
        XCTAssertEqual(state(["model": "Opus 5.5"], launch).model, "opus", "the name /model printed")
        XCTAssertEqual(state(["model": "haiku"], launch).efforts, [], "a model that doesn't think offers no level")
    }

    func testAnotherProvidersModelIsShownChecked() {
        let s = state(["model": "glm-4.6"])
        XCTAssertNil(s.model)
        XCTAssertEqual(s.unlisted, "glm-4.6")
        XCTAssertEqual(s.modelName, "glm-4.6")
    }

    func testAliasesAreNamedWithWhatTheyRun() {
        let s = state(["model": "glm-4.6", "models": ["aliases": ["sonnet": "glm-4.6", "haiku": "glm-4.5-air"], "configured": ["kimi-k2", "GLM-4.6"]]])
        XCTAssertEqual(names(s), ["Fable", "Opus", "Sonnet → glm-4.6", "Haiku → glm-4.5-air", "kimi-k2"])
        XCTAssertEqual(s.model, "sonnet")
        XCTAssertEqual(AgentPickerState.assumed("sonnet", aliases: HerdrAgentSettings(["models": ["aliases": ["sonnet": "glm-4.6"]]]).aliases), "glm-4.6")
        XCTAssertEqual(AgentPickerState.assumed("opus", aliases: [:]), "opus")
    }

    func testAConfiguredModelInUseIsTheCheckedOne() {
        let s = state(["model": "kimi-k2", "models": ["aliases": [:], "configured": ["kimi-k2"]]])
        XCTAssertEqual(names(s), ["Fable", "Opus", "Sonnet", "Haiku", "kimi-k2"])
        XCTAssertEqual(s.model, "kimi-k2")
    }

    func testAMappedAliasIsNotCheckedByItsFamilyName() {
        // The transcript still names Claude's Sonnet, while the alias now runs GLM.
        let s = state(["model": "claude-sonnet-4-5", "models": ["aliases": ["sonnet": "glm-4.6"]]])
        XCTAssertNil(s.model)
        XCTAssertEqual(s.unlisted, "claude-sonnet-4-5")
        XCTAssertEqual(s.modelName, "Sonnet 4.5")
    }

    func testBeforeAnyReplyWhatTheSessionStartedWithIsInUse() {
        let s = state(["model": .null, "models": ["aliases": [:], "configured": ["deepseek-chat"], "default": "deepseek-chat"]])
        XCTAssertEqual(s.model, "deepseek-chat")

        // The server's `start` and `effort`: an alias as is.
        let started = state(["models": ["start": "opus", "effort": "XHigh"]], launch)
        XCTAssertEqual(started.model, "opus")
        XCTAssertEqual(started.modelName, "Opus")
        XCTAssertEqual(started.effort, "xhigh")
        XCTAssertEqual(started.effortName, L("Extra high"))
        XCTAssertFalse(started.modelSet, "not the transcript's: quiet")
        XCTAssertFalse(started.effortSet)

        // Nothing from the session: what Claude Code starts on with no flags.
        let config = state([:], launch)
        XCTAssertEqual(config.model, "sonnet")
        XCTAssertEqual(config.modelName, "Sonnet")
        XCTAssertEqual(config.effortName, L("Medium"))

        // The transcript comes first.
        let said = state(["model": "claude-haiku-4-5", "effort": "low", "models": ["start": "opus", "effort": "max"]], launch)
        XCTAssertEqual(said.model, "haiku")
        XCTAssertEqual(said.effortName, L("Low"))
    }

    func testAnOldMacIsStaleAndNamesNothing() {
        let s = state(nil)
        XCTAssertTrue(s.stale)
        XCTAssertNil(s.model)
        XCTAssertNil(s.unlisted)
        XCTAssertEqual(s.modelName, L("Default"))
        XCTAssertEqual(s.effortName, L("Default"))
        XCTAssertNil(state(["effort": "auto"]).effort, "auto: no level named, nothing checked")
    }

    func testAliasesReadAsClaudeCodesMenuHasThem() {
        XCTAssertEqual(HerdrAgentSettings.displayName("opus"), "Opus")
        XCTAssertEqual(HerdrAgentSettings.displayName("opus[1m]"), "Opus (1M)")
        XCTAssertEqual(HerdrAgentSettings.displayName("claude-opus-5-5"), "Opus 5.5")
        XCTAssertEqual(HerdrAgentSettings.displayName("claude-sonnet-4-5-20250929[1m]"), "Sonnet 4.5 (1M)")
        XCTAssertEqual(HerdrAgentSettings.displayName("opusplan"), "opusplan")
        XCTAssertEqual(HerdrAgentSettings.displayName("glm-4.6"), "glm-4.6")
    }

    func testStartAndEffortAreRead() {
        let s = HerdrAgentSettings(["models": ["start": " opus ", "effort": "HIGH", "default": .null]])
        XCTAssertEqual(s.startModel, "opus")
        XCTAssertEqual(s.startEffort, "high")
        XCTAssertEqual(s.current, "opus")
        XCTAssertEqual(s.currentEffort, "high")
        XCTAssertNil(HerdrAgentSettings(["models": ["aliases": [:]]]).startModel, "an older Mac sends none")
    }

    func testCustomModelIDs() {
        XCTAssertEqual(HerdrAgentSettings.customModel("  glm-4.6\n"), "glm-4.6")
        XCTAssertNil(HerdrAgentSettings.customModel("   "))
        XCTAssertNil(HerdrAgentSettings.customModel("glm 4.6"))
    }
}
