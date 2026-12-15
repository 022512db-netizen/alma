package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.L10n
import org.junit.Assert.assertEquals
import org.junit.Test
import java.io.File

class SteeringDeliveryTest {
    private fun msg(id: String, role: String, metaJson: String = "{}"): ChatMessage {
        val raw = """{"id":"$id","threadId":"t1","message":{"role":"$role","parts":[{"type":"text","text":"hi"}]},"metadata":$metaJson}"""
        return ChatMessage.from(JsonValue.parse(raw))!!
    }

    @Test fun statesFollowLifecycle() {
        val u1 = msg("u1", "user")
        val a1 = msg("a1", "assistant")
        val steerQueued = msg("s1", "user", """{"steering":true,"steeringState":"queued"}""")
        val steerDelivered = msg("s1", "user", """{"steering":true,"steeringState":"delivered"}""")
        val steerDropped = msg("s1", "user", """{"steering":true,"steeringState":"dropped"}""")
        val steerLegacy = msg("s2", "user", """{"steering":true}""")
        val a2 = msg("a2", "assistant")

        assertEquals(mapOf("s1" to SteeringDeliveryState.Queued), SteeringDeliveryState.states(listOf(u1, a1, steerQueued), generating = true))
        assertEquals(mapOf("s1" to SteeringDeliveryState.Dropped), SteeringDeliveryState.states(listOf(u1, a1, steerQueued), generating = false))
        assertEquals(mapOf("s1" to SteeringDeliveryState.Dropped), SteeringDeliveryState.states(listOf(u1, a1, steerDropped), generating = false))
        assertEquals(mapOf("s1" to SteeringDeliveryState.Delivered), SteeringDeliveryState.states(listOf(u1, a1, steerDropped), generating = true))
        assertEquals(mapOf("s1" to SteeringDeliveryState.Delivered), SteeringDeliveryState.states(listOf(u1, a1, steerDropped, a2), generating = false))
        assertEquals(mapOf("s1" to SteeringDeliveryState.Delivered), SteeringDeliveryState.states(listOf(u1, a1, steerDelivered), generating = true))
        assertEquals(mapOf("s1" to SteeringDeliveryState.Delivered), SteeringDeliveryState.states(listOf(u1, a1, steerDelivered), generating = false))
        assertEquals(mapOf("s2" to SteeringDeliveryState.Queued), SteeringDeliveryState.states(listOf(u1, a1, steerLegacy), generating = true))
        assertEquals(emptyMap<String, SteeringDeliveryState>(), SteeringDeliveryState.states(listOf(u1, a1, steerLegacy), generating = false))

        val opt = msg("optimistic-1", "user", """{"steering":true,"steeringState":"queued"}""")
        assertEquals(emptyMap<String, SteeringDeliveryState>(), SteeringDeliveryState.states(listOf(u1, a1, opt), generating = true))
        val personal = msg("p1", "user", """{"steering":true,"personalBusy":true}""")
        assertEquals(emptyMap<String, SteeringDeliveryState>(), SteeringDeliveryState.states(listOf(u1, a1, personal), generating = true))
    }

    @Test fun chineseTranslationsMatchKeys() {
        val t = L10n.Table()
        t.load(File("src/main/assets/l10n/zh-Hans.strings").readText(Charsets.UTF_8))
        assertEquals("已收到 · 等待送入模型", t.lookup("Received · waiting for model"))
        assertEquals("已送入模型", t.lookup("Sent to model"))
        assertEquals("已停止 · 未送入模型", t.lookup("Stopped · not sent to model"))
        assertEquals("1 条中途补充消息尚未送入模型", t.lookup("1 steering message had not reached the model"))
        assertEquals("3 条中途补充消息尚未送入模型", t.lookup("3 steering messages had not reached the model"))
        assertEquals("发送给模型", t.lookup("Send to model"))
    }
}
