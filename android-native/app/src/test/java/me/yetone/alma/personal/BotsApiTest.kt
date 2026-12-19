package me.yetone.alma.personal

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

/** Wire-contract decoding and live speaking-bot state tests (port of BotsTests.swift). */
class BotsApiTest {
    private fun json(s: String): JsonValue = requireNotNull(JsonValue.parse(s))

    /** A bot's bound chats ride on its profile; a chat without an id is dropped (X: Ari_Yin_). */
    @Test fun decodesBotChannelBindings() {
        val bot = BotProfile.from(
            json(
                """
                {"id": "writer", "slug": "writer", "name": "Writer",
                 "channels": [
                   {"platform": "feishu", "chatId": "oc_1", "name": "Design review", "botId": "writer"},
                   {"platform": "weixin", "chatId": "wx_yin", "botId": "writer"},
                   {"platform": "telegram", "chatId": ""}
                 ]}
                """.trimIndent(),
            ),
        )
        assertEquals(listOf("feishu:oc_1", "weixin:wx_yin"), bot?.channels?.map { it.id })
        assertEquals("Design review", bot?.channels?.first()?.displayName)
        assertEquals("wx_yin", bot?.channels?.last()?.displayName)
        assertEquals(emptyList<BotChannelBinding>(), BotProfile.from(json("""{"id": "alma"}"""))?.channels)
    }

    /** The bind sheet offers external chats only, minus the bot's own. */
    @Test fun bindableChatsSkipTeamChannelsAndOwnChats() {
        val targets = listOf(
            GroupTarget("team_channel", "team", "t1", "General"),
            GroupTarget("external_group", "feishu", "oc_1", "Design review"),
            GroupTarget("external_dm", "weixin", "wx_yin", "Yin"),
        )
        assertEquals(listOf("wx_yin"), bindableChats(targets, setOf("feishu:oc_1")).map { it.targetId })
    }

    @Test fun decodesBotProposalNestedInputAndTemplateDescription() {
        val proposal = BotProposal.from(
            json(
                """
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
                """.trimIndent(),
            ),
        )
        assertNotNull(proposal)
        assertEquals("SecBot", proposal!!.name)
        assertEquals("sec", proposal.slug)
        assertEquals("Audits code changes", proposal.description)
        assertEquals("Dedicated security reviews", proposal.reason)
        assertEquals("🛡️", proposal.avatar)

        val tpl = BotTemplate.from(
            json(
                """
                {
                  "id": "designer",
                  "name": "Designer",
                  "slug": "designer",
                  "avatar": "🎨",
                  "color": "#ec4899",
                  "description": "Visual craft and UX critiques"
                }
                """.trimIndent(),
            ),
        )
        assertNotNull(tpl)
        assertEquals("Visual craft and UX critiques", tpl!!.summary)
        assertEquals("designer", tpl.slug)
    }

    @Test fun decodesRoomGoalAndRuntimeTurnCounter() {
        val room = BotRoom.from(
            json(
                """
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
                """.trimIndent(),
            ),
        )
        assertNotNull(room)
        assertEquals("roundtable", room!!.mode)
        assertEquals(4, room.consecutiveBotTurns)
        assertEquals(2, room.members.size)
        assertEquals("Ship v2", room.activeGoal?.title)
        assertEquals("Merged", room.activeGoal?.tasks?.first()?.resultSummary)
        assertEquals("Use native UI", room.activeGoal?.decisions?.first()?.text)
    }

    @Test fun tracksAndClearsSpeakingBotFromThreadGeneratingEvents() {
        val model = BotsModel(CoroutineScope(SupervisorJob() + Dispatchers.Unconfined))
        model.handleThreadGenerating(
            threadId = "th_room_1",
            isGenerating = true,
            data = json("""{"id":"th_room_1","isGenerating":true,"botAuthor":{"botId":"bot_dev","slug":"dev","name":"Dev","avatar":"🛠️","color":"#10b981"}}"""),
        )
        assertEquals("dev", model.speakingBot("th_room_1")?.slug)
        assertEquals("Dev", model.speakingBot("th_room_1")?.name)

        model.handleThreadGenerating(
            threadId = "th_room_1",
            isGenerating = false,
            data = json("""{"id":"th_room_1","isGenerating":false}"""),
        )
        assertNull(model.speakingBot("th_room_1"))
    }

    @Test
    fun groupRoomTitleNamesTheRoomAfterItsBots() {
        assertEquals("", botGroupRoomTitle(emptyList(), chinese = false))
        assertEquals("Ada", botGroupRoomTitle(listOf("Ada"), chinese = false))
        assertEquals("Ada & Bo", botGroupRoomTitle(listOf("Ada", "Bo"), chinese = false))
        assertEquals("Ada, Bo & Cy", botGroupRoomTitle(listOf("Ada", "Bo", "Cy"), chinese = false))
        assertEquals("Ada, Bo & 3 more", botGroupRoomTitle(listOf("Ada", "Bo", "Cy", "Di", "Ed"), chinese = false))
        assertEquals("Ada 和 Bo", botGroupRoomTitle(listOf("Ada", "Bo"), chinese = true))
        assertEquals("Ada、Bo 和另外 3 位", botGroupRoomTitle(listOf("Ada", "Bo", "Cy", "Di", "Ed"), chinese = true))
    }
}
