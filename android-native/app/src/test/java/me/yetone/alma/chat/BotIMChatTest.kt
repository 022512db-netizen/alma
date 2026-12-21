package me.yetone.alma.chat

import java.time.Instant
import java.time.ZoneId
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.L10n
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * A bot room and a bot's DM read like a messenger: which messages draw a
 * bubble, how one sender's run groups, and where the clock shows.
 */
class BotIMChatTest {
    private val zone: ZoneId = ZoneId.of("Asia/Shanghai")

    private fun at(hour: Int, minute: Int, second: Int = 0, day: Int = 21): Instant =
        Instant.parse("2026-12-%02dT%02d:%02d:%02dZ".format(day, hour, minute, second))

    private fun text(i: Int, t: String) = Part(index = i, kind = PartKind.Text, text = t)
    private fun reasoning(i: Int) = Part(index = i, kind = PartKind.Reasoning, text = "hm", state = "done")
    private fun tool(i: Int, name: String = "Bash") =
        Part(index = i, kind = PartKind.Tool, toolName = name, toolCallId = "c$i", state = "done")
    private fun image(i: Int, url: String = "http://localhost/img.png") =
        Part(index = i, kind = PartKind.File, mediaType = "image/png", url = url, filename = "img.png")

    private fun bot(botId: String, name: String) =
        JsonValue.of("botId" to botId, "slug" to botId, "name" to name)

    private fun message(
        id: String,
        role: MessageRole,
        parts: List<Part>,
        at: Instant,
        author: JsonValue? = null,
    ): ChatMessage {
        val meta = if (author == null) MessageMetadata() else MessageMetadata(JsonValue.of("botAuthor" to author))
        return ChatMessage(id, "t1", role, parts, meta, at)
    }

    @Test fun aReplyOfToolCallsAloneDrawsNoRow() {
        val rows = BotIMChat.rows(
            listOf(
                message("a", MessageRole.Assistant, listOf(reasoning(0), tool(1), Part(2, PartKind.StepStart)), at(7, 0), bot("luna", "Luna")),
            ),
            zone,
        )
        assertEquals(1, rows.size)
        assertNull(rows[0])
    }

    @Test fun reasonsAndToolsNeverReachTheBubble() {
        val m = message(
            "a", MessageRole.Assistant,
            listOf(reasoning(0), text(1, "on it"), tool(2), text(3, "done")),
            at(7, 0), bot("luna", "Luna"),
        )
        assertEquals("on it\n\ndone", BotIMChat.visibleText(m))
    }

    @Test fun aMessageWithAPictureIsShownEvenWithNoWords() {
        val m = message("a", MessageRole.Assistant, listOf(image(0)), at(7, 0), bot("luna", "Luna"))
        assertEquals("", BotIMChat.visibleText(m))
        assertEquals(1, BotIMChat.files(m).size)
        assertNotNull(BotIMChat.rows(listOf(m), zone)[0])
    }

    @Test fun oneSendersMessagesWithinTwoMinutesAreOneRun() {
        val luna = bot("luna", "Luna")
        val rows = BotIMChat.rows(
            listOf(
                message("a", MessageRole.Assistant, listOf(text(0, "first")), at(7, 0), luna),
                message("b", MessageRole.Assistant, listOf(text(0, "second")), at(7, 1, 30), luna),
            ),
            zone,
        ).filterNotNull()
        assertEquals(2, rows.size)
        assertTrue(rows[0].head)
        assertTrue(!rows[0].tail)
        assertTrue(!rows[1].head)
        assertTrue(rows[1].tail)
        assertEquals(BotIMChat.GAP_IN_RUN, rows[1].gap)
    }

    @Test fun anotherSenderStartsANewRun() {
        val rows = BotIMChat.rows(
            listOf(
                message("a", MessageRole.Assistant, listOf(text(0, "hi")), at(7, 0), bot("luna", "Luna")),
                message("b", MessageRole.Assistant, listOf(text(0, "hey")), at(7, 0, 20), bot("nova", "Nova")),
            ),
            zone,
        ).filterNotNull()
        assertTrue(rows[1].head)
        assertEquals(BotIMChat.GAP_BETWEEN, rows[1].gap)
        assertTrue(rows[0].tail)
    }

    @Test fun theReadersOwnMessagesFormTheirOwnRun() {
        val rows = BotIMChat.rows(
            listOf(
                message("a", MessageRole.User, listOf(text(0, "one")), at(7, 0)),
                message("b", MessageRole.User, listOf(text(0, "two")), at(7, 0, 30)),
            ),
            zone,
        ).filterNotNull()
        assertTrue(rows[0].self)
        assertNull(rows[0].author)
        assertTrue(!rows[1].head)
    }

    @Test fun aPauseOfFiveMinutesEarnsATimeSeparator() {
        val luna = bot("luna", "Luna")
        val rows = BotIMChat.rows(
            listOf(
                message("a", MessageRole.Assistant, listOf(text(0, "first")), at(7, 0), luna),
                message("b", MessageRole.Assistant, listOf(text(0, "later")), at(7, 6), luna),
            ),
            zone,
        ).filterNotNull()
        // 07:00 and 07:06 UTC, read on a Shanghai phone.
        assertEquals("15:00", rows[0].stamp)
        assertEquals("15:06", rows[1].stamp)
        // A pause ends the run, however short the run's own gap was.
        assertTrue(rows[1].head)
        assertEquals(BotIMChat.GAP_BETWEEN, rows[1].gap)
    }

    @Test fun noSeparatorWithinFiveMinutes() {
        val luna = bot("luna", "Luna")
        val rows = BotIMChat.rows(
            listOf(
                message("a", MessageRole.Assistant, listOf(text(0, "first")), at(7, 0), luna),
                message("b", MessageRole.Assistant, listOf(text(0, "still here")), at(7, 4, 59), luna),
            ),
            zone,
        )
        assertEquals("15:00", rows[0]?.stamp)
        assertNull(rows[1]?.stamp)
    }

    @Test fun aNewDayEarnsATimeSeparator() {
        val luna = bot("luna", "Luna")
        val rows = BotIMChat.rows(
            listOf(
                message("a", MessageRole.Assistant, listOf(text(0, "night")), at(15, 59, day = 20), luna),
                message("b", MessageRole.Assistant, listOf(text(0, "morning")), at(16, 0, 30, day = 20), luna),
            ),
            zone,
        ).filterNotNull()
        // 15:59 and 16:00 UTC are 23:59 and 00:00 in Shanghai: the day turned.
        assertEquals("23:59", rows[0].stamp)
        assertEquals("00:00", rows[1].stamp)
        assertTrue(rows[1].head)
    }

    @Test fun aToolOnlyReplyBetweenTwoDoesNotBreakTheRun() {
        val luna = bot("luna", "Luna")
        val rows = BotIMChat.rows(
            listOf(
                message("a", MessageRole.Assistant, listOf(text(0, "one")), at(7, 0), luna),
                message("b", MessageRole.Assistant, listOf(tool(0)), at(7, 0, 40), luna),
                message("c", MessageRole.Assistant, listOf(text(0, "two")), at(7, 1, 20), luna),
            ),
            zone,
        )
        assertNull(rows[1])
        val drawn = rows.filterNotNull()
        assertEquals(2, drawn.size)
        assertTrue(!drawn[1].head)
        assertEquals(BotIMChat.GAP_IN_RUN, drawn[1].gap)
    }

    @Test fun theTightenedCornerLandsOnceOnARunsLastBubble() {
        val luna = bot("luna", "Luna")
        val rows = BotIMChat.rows(
            listOf(
                message("a", MessageRole.Assistant, listOf(text(0, "one")), at(7, 0), luna),
                message("b", MessageRole.Assistant, listOf(text(0, "two")), at(7, 0, 20), luna),
                message("c", MessageRole.Assistant, listOf(text(0, "three")), at(7, 0, 40), luna),
            ),
            zone,
        ).filterNotNull()
        assertEquals(listOf(false, false, true), rows.map { it.tail })
    }

    @Test fun systemNoticesDrawNoRow() {
        val rows = BotIMChat.rows(
            listOf(message("a", MessageRole.System, listOf(text(0, "room resumed")), at(7, 0))),
            zone,
        )
        assertNull(rows[0])
    }

    @Test fun theStampsClockIsTheReadersZone() {
        assertEquals("15:49", BotIMChat.stampLabel(Instant.parse("2026-12-21T07:49:00Z"), ZoneId.of("Asia/Shanghai")))
    }

    /** The capsule over the composer reads in Chinese too. */
    @Test fun theSpeakingCapsuleKeyIsTranslated() {
        val table = L10n.Table()
        for (f in listOf("zh-Hans.strings", "zh-Hans.android.strings")) {
            table.load(java.io.File("src/main/assets/l10n/$f").readText())
        }
        assertEquals("Luna 正在思考", table.lookup("Luna is thinking"))
        assertEquals("Luna 正在思考…", table.lookup("Luna is thinking…"))
    }
}
