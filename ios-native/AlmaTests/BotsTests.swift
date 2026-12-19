import XCTest
@testable import Alma

/// Wire-contract decoding and live speaking-bot state tests for multi-bot
/// personal agents, collaborative rooms, goal blackboards, and group chats.
@MainActor
final class BotsTests: XCTestCase {
    private func json(_ s: String) -> JSONValue { JSONValue.parse(s)! }

    /// The list's swipe and context menu and the bot's page ask the same
    /// question before deleting (X: @AXmake110).
    func testDeleteBotConfirmationNamesTheBot() {
        // In whatever language the simulator runs: the name filled in.
        let title = botDeleteTitle("Writer")
        XCTAssertTrue(title.contains("“Writer”"), title)
        XCTAssertFalse(title.contains("%@"), title)
        XCTAssertFalse(botDeleteMessage.isEmpty)
    }

    /// A bot's bound chats (Feishu, WeChat, …) ride on its profile and on
    /// /api/groups/targets; a chat without an id is dropped (X: Ari_Yin_).
    func testDecodesBotChannelBindings() {
        let bot = BotProfile(json(#"""
        {"id": "writer", "slug": "writer", "name": "Writer", "enabled": true,
         "channels": [
           {"platform": "feishu", "chatId": "oc_1", "name": "Design review", "botId": "writer"},
           {"platform": "weixin", "chatId": "wx_yin", "botId": "writer"},
           {"platform": "telegram", "chatId": ""}
         ]}
        """#))
        XCTAssertEqual(bot?.channels.map(\.id), ["feishu:oc_1", "weixin:wx_yin"])
        XCTAssertEqual(bot?.channels.first?.displayName, "Design review")
        XCTAssertEqual(bot?.channels.last?.displayName, "wx_yin")
        XCTAssertEqual(bot?.channels.last?.botId, "writer")

        let plain = BotProfile(json(#"{"id": "alma", "slug": "alma", "name": "Alma", "enabled": true}"#))
        XCTAssertEqual(plain?.channels, [])
    }

    func testDecodesBotProposalWithNestedInputAndTemplateDescription() {
        let proposal = BotProposal(json(#"""
        {
          "id": "bprop_abc",
          "proposedByBotId": "alma",
          "reason": "Dedicated security reviews",
          "status": "pending",
          "input": {
            "name": "SecBot",
            "slug": "sec",
            "avatar": "🛡️",
            "color": "#ef4444",
            "description": "Audits code changes"
          }
        }
        """#))
        XCTAssertEqual(proposal?.id, "bprop_abc")
        XCTAssertEqual(proposal?.name, "SecBot")
        XCTAssertEqual(proposal?.slug, "sec")
        XCTAssertEqual(proposal?.description, "Audits code changes")
        XCTAssertEqual(proposal?.reason, "Dedicated security reviews")
        XCTAssertEqual(proposal?.avatar, "🛡️")

        let tpl = BotTemplate(json(#"""
        {
          "id": "designer",
          "name": "Designer",
          "slug": "designer",
          "avatar": "🎨",
          "color": "#ec4899",
          "description": "Visual craft and UX critiques"
        }
        """#))
        XCTAssertEqual(tpl?.id, "designer")
        XCTAssertEqual(tpl?.summary, "Visual craft and UX critiques")
        XCTAssertEqual(tpl?.slug, "designer")
    }

    func testGroupRoomTitleNamesTheRoomAfterItsBots() {
        XCTAssertEqual(botGroupRoomTitle([]), "")
        XCTAssertEqual(botGroupRoomTitle(["Ada"]), "Ada")
        // In the language the app runs in (a Chinese simulator says 和).
        let zh = Bundle.main.preferredLocalizations.first?.hasPrefix("zh") == true
        XCTAssertEqual(botGroupRoomTitle(["Ada", "Bo"]), zh ? "Ada 和 Bo" : "Ada & Bo")
        XCTAssertEqual(botGroupRoomTitle(["Ada", "Bo", "Cy"]), zh ? "Ada、Bo 和 Cy" : "Ada, Bo & Cy")
        XCTAssertEqual(botGroupRoomTitle(["Ada", "Bo", "Cy", "Di", "Ed"]), zh ? "Ada、Bo 和另外 3 位" : "Ada, Bo & 3 more")
    }

    func testDecodesRoomGoalAndRuntimeTurnCounter() {
        let room = BotRoom(json(#"""
        {
          "threadId": "th_room_42",
          "title": "Launch Squad",
          "mode": "roundtable",
          "maxConsecutiveTurns": 6,
          "budgetUsd": 5.0,
          "spentUsd": 1.25,
          "paused": false,
          "members": [
            {"botId": "alma", "slug": "alma", "name": "Alma", "color": "#6366f1", "role": "lead"},
            {"botId": "bot_dev", "slug": "dev", "name": "Dev", "avatar": "🛠️", "color": "#10b981", "role": "member"}
          ],
          "goal": {
            "id": "goal_1",
            "roomThreadId": "th_room_42",
            "title": "Ship v2",
            "objective": "Ship across Desktop, iOS, and Android",
            "acceptanceCriteria": ["All tests green"],
            "decisions": [{"text": "Use native UI", "byBotId": "alma", "at": "2026-12-17T00:00:00Z"}],
            "status": "executing",
            "tasks": [
              {"id": "gtask_1", "goalId": "goal_1", "title": "Implement API", "ownerBotId": "bot_dev", "dependsOn": [], "status": "done", "resultSummary": "Merged"}
            ]
          },
          "runtime": {
            "speakingBotId": "bot_dev",
            "queuedBotIds": ["alma"],
            "consecutiveBotTurns": 4
          }
        }
        """#))
        XCTAssertEqual(room?.threadId, "th_room_42")
        XCTAssertEqual(room?.mode, "roundtable")
        XCTAssertEqual(room?.consecutiveBotTurns, 4)
        XCTAssertEqual(room?.members.count, 2)
        XCTAssertEqual(room?.activeGoal?.title, "Ship v2")
        XCTAssertEqual(room?.activeGoal?.tasks.first?.resultSummary, "Merged")
        XCTAssertEqual(room?.activeGoal?.decisions.first?.text, "Use native UI")
    }

    func testTracksAndClearsSpeakingBotFromThreadGeneratingEvents() {
        let model = BotsModel()
        model.handleThreadGenerating(
            threadId: "th_room_1",
            isGenerating: true,
            data: json(##"{"id":"th_room_1","isGenerating":true,"botAuthor":{"botId":"bot_dev","slug":"dev","name":"Dev","avatar":"🛠️","color":"#10b981"}}"##)
        )
        XCTAssertEqual(model.speakingBot(for: "th_room_1")?.slug, "dev")
        XCTAssertEqual(model.speakingBot(for: "th_room_1")?.name, "Dev")

        model.handleThreadGenerating(
            threadId: "th_room_1",
            isGenerating: false,
            data: json(#"{"id":"th_room_1","isGenerating":false}"#)
        )
        XCTAssertNil(model.speakingBot(for: "th_room_1"))
    }
}
