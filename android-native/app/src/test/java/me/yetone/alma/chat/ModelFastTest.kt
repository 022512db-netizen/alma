package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test

/**
 * Discord (Blues): the phone had no Fast switch. A model offers Fast when it
 * has a priority service tier, or is an ACP agent that advertised its own
 * Fast switch, the same test as the desktop composer's cmpSupportsFast.
 */
class ModelFastTest {
    private fun model(json: String) = ModelInfo.from(JsonValue.parse(json))!!

    @Test fun priorityTierOffersFast() {
        val m = model("""{"providerId":"openai","id":"gpt-5.5","capabilities":{"serviceTiers":["default","priority"]}}""")
        assertTrue(m.fast)
        assertFalse(m.fastByDefault)
    }

    @Test fun defaultPriorityIsOnUntilChosen() {
        val m = model("""{"providerId":"openai","id":"gpt-5.5","capabilities":{"serviceTiers":["priority"],"defaultServiceTier":"priority"}}""")
        assertTrue(m.fast)
        assertTrue(m.fastByDefault)
    }

    @Test fun acpFastNeedsAnAcpProvider() {
        assertTrue(model("""{"providerId":"codex","providerType":"acp","id":"gpt","capabilities":{"acpFastMode":true}}""").fast)
        assertFalse(model("""{"providerId":"x","providerType":"openai","id":"gpt","capabilities":{"acpFastMode":true}}""").fast)
        assertFalse(model("""{"providerId":"x","id":"m","capabilities":{"reasoning":true}}""").fast)
    }

    @Test fun threadKeepsItsChoiceThroughTheCache() {
        val t = ChatThread.from(JsonValue.parse("""{"id":"t1","title":"x","fastMode":true,"createdAt":"2026-12-12T00:00:00Z","updatedAt":"2026-12-12T00:00:00Z"}"""))!!
        assertEquals(true, t.fastMode)
        assertEquals(true, ChatThread.from(t.cacheJSON(keepPath = false))!!.fastMode)
        assertNull(ChatThread.from(JsonValue.parse("""{"id":"t2","title":"x"}"""))!!.fastMode)
    }
}
