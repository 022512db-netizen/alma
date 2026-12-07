package me.yetone.alma.personal

import me.yetone.alma.chat.ChatMessage
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test
import java.time.Instant

/** "你拍了拍 Alma" lines (Discord: Alex). Mirrors iOS PersonalPatsTests. */
class PersonalPatsTest {
    private val base = 1_800_000_000L
    private fun at(id: String, minutes: Long): ChatMessage {
        val iso = Instant.ofEpochSecond(base + minutes * 60).toString()
        return ChatMessage.from(JsonValue.parse(
            """{"id":"$id","createdAt":"$iso","metadata":{},"message":{"role":"assistant","parts":[{"type":"text","text":"hi"}]}}""",
        ))!!
    }
    private fun pat(minutes: Long) = Instant.ofEpochSecond(base + minutes * 60)

    @Test fun aPatGoesAboveTheMessageAfterIt() {
        val p = PersonalPats.placed(listOf(at("a", 0), at("b", 10)), listOf(pat(5)))
        assertEquals(mapOf("b" to listOf(pat(5))), p.above)
        assertEquals(emptyList<Instant>(), p.tail)
    }

    @Test fun aPatAfterTheLastMessageGoesAtTheEnd() {
        val p = PersonalPats.placed(listOf(at("a", 0), at("b", 10)), listOf(pat(12), pat(11)))
        assertEquals(emptyMap<String, List<Instant>>(), p.above)
        assertEquals(listOf(pat(11), pat(12)), p.tail)
    }

    @Test fun aPatBeforeTheLoadedPageIsLeftOut() {
        val p = PersonalPats.placed(listOf(at("a", 0)), listOf(pat(-5)))
        assertEquals(emptyMap<String, List<Instant>>(), p.above)
        assertEquals(emptyList<Instant>(), p.tail)
    }

    @Test fun noMessagesYetPutsThePatAtTheEnd() {
        assertEquals(listOf(pat(1)), PersonalPats.placed(emptyList(), listOf(pat(1))).tail)
    }

    @Test fun patsFromAnotherDeviceJoinThisPhonesOnce() {
        val mine = listOf(pat(1), pat(5))
        val theirs = listOf(pat(1).plusMillis(400), pat(3))
        assertEquals(listOf(pat(1), pat(3), pat(5)), PersonalPats.joined(mine, theirs))
        assertEquals(listOf(pat(1).plusMillis(400), pat(3)), PersonalPats.joined(emptyList(), theirs))
    }
}
