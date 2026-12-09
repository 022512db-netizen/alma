package me.yetone.alma.app

import me.yetone.alma.agents.HerdrSnapshot
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** How much the phone says, and how loudly (X: @Orz_C). */
class NotifyPrefsTest {
    @Test fun levels() {
        val g = NotifyGate { 0L }
        assertTrue(g.allows(NotifyPrefs(NotifyLevel.All), urgent = false))
        assertFalse(g.allows(NotifyPrefs(NotifyLevel.Needs), urgent = false))
        assertTrue(g.allows(NotifyPrefs(NotifyLevel.Needs), urgent = true))
        assertFalse(g.allows(NotifyPrefs(NotifyLevel.Off), urgent = true))
        assertEquals(Ring.None, g.local(NotifyPrefs(NotifyLevel.Off), urgent = true))
        assertEquals(Ring.None, g.remote(NotifyPrefs(NotifyLevel.Needs), urgent = false, quiet = false))
    }

    @Test fun soundOffAndQuietPushesDontRing() {
        val g = NotifyGate { 0L }
        assertEquals(Ring.Quiet, g.local(NotifyPrefs(sound = false), urgent = true))
        assertEquals(Ring.Quiet, g.remote(NotifyPrefs(sound = false), urgent = true, quiet = false))
        assertEquals(Ring.Quiet, g.remote(NotifyPrefs(), urgent = false, quiet = true))
        assertEquals(Ring.Sound, g.remote(NotifyPrefs(), urgent = false, quiet = false))
    }

    @Test fun batchingRingsOncePerWindow() {
        var now = 0L
        val g = NotifyGate { now }
        val p = NotifyPrefs(batch = 15)
        assertEquals(Ring.Sound, g.local(p, urgent = false))
        now += 60_000
        assertEquals(Ring.Quiet, g.local(p, urgent = false))
        now += 13 * 60_000
        assertEquals(Ring.Quiet, g.local(p, urgent = false))
        // A question never waits for the window.
        assertEquals(Ring.Sound, g.local(p, urgent = true))
        now += 60_000
        assertEquals(Ring.Sound, g.local(p, urgent = false))
        // Immediately: every one rings.
        assertEquals(Ring.Sound, g.local(NotifyPrefs(), urgent = false))
        assertEquals(Ring.Sound, g.local(NotifyPrefs(), urgent = false))
    }

    @Test fun whatWaitsOnTheUser() {
        assertTrue(NotifyGate.urgent("question", null, null))
        assertTrue(NotifyGate.urgent("agent", "herdr.blocked", null))
        assertTrue(NotifyGate.urgent("agent", null, null))
        assertFalse(NotifyGate.urgent("agent", "herdr.done", null))
        assertFalse(NotifyGate.urgent("reply", null, null))
        assertTrue(NotifyGate.urgent("legion", null, "ask-1"))
        assertFalse(NotifyGate.urgent("legion", null, null))
    }

    @Test fun storedBatchIsOneOfTheChoices() {
        assertEquals(0, NotifyPrefs.batchOf(null))
        assertEquals(0, NotifyPrefs.batchOf(7))
        assertEquals(60, NotifyPrefs.batchOf(60))
        assertEquals(NotifyLevel.All, NotifyLevel.of("nonsense"))
        assertEquals(NotifyLevel.Needs, NotifyLevel.of("needs"))
    }

    private fun mesh(vararg terms: Pair<String, String>): HerdrSnapshot = HerdrSnapshot.from(JsonValue.of(
        "workspaces" to listOf(JsonValue.of("workspace_id" to "w", "label" to "w")),
        "tabs" to terms.map { JsonValue.of("tab_id" to "tab-" + it.first, "workspace_id" to "w", "label" to "") },
        "panes" to terms.map { (t, core) ->
            JsonValue.of("pane_id" to "hc:$t", "workspace_id" to "w", "tab_id" to "tab-$t", "terminal_id" to t, "machine_id" to core, "agent" to "claude", "agent_status" to "working")
        },
    ))

    @Test fun mirrorsAreTheCoresThePairedComputersServe() {
        // The Mac serves core A and lists B's t9; the Studio serves B.
        val mac = mesh("t3" to "A", "box/t9" to "B", "pc/t1" to "C")
        val studio = mesh("t9" to "B", "t4" to "B")
        assertEquals(listOf("A", "B"), NotifyPrefs.mirrors(listOf(mac, studio)))
        assertEquals(listOf("A"), NotifyPrefs.mirrors(listOf(mac)))
        assertEquals(emptyList<String>(), NotifyPrefs.mirrors(emptyList()))
    }

    @Test fun registrationBody() {
        val j = NotifyPrefs(NotifyLevel.Needs, sound = false, batch = 15).body(listOf("A", "B"), "zh")
        assertEquals("needs", j["level"]?.string)
        assertEquals(false, j["sound"]?.bool)
        assertEquals(15, j["batch"]?.int)
        assertEquals(listOf("A", "B"), j["mirrors"]?.array?.map { it.string })
        assertEquals("zh", j["lang"]?.string)
    }
}
