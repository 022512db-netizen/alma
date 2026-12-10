package me.yetone.alma.chat

import me.yetone.alma.support.KeyValue
import me.yetone.alma.support.PairingScoped
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Test

/**
 * The phone drives one computer's Alma at a time and switches between them
 * from the thread list. What it keeps for a computer (unsent messages,
 * drafts, the picked model) must stay with that computer: a message written
 * for one is never shown, or sent, on another.
 */
class PairingScopedTest {
    private class Memory : KeyValue {
        val map = HashMap<String, String>()
        override fun get(key: String) = map[key]
        override fun set(key: String, value: String?) { if (value == null) map.remove(key) else map[key] = value }
        override fun contains(key: String) = map.containsKey(key)
    }

    private lateinit var mem: Memory
    private lateinit var saved: KeyValue

    @Before fun swap() { saved = PairingScoped.store; mem = Memory(); PairingScoped.store = mem }
    @After fun restore() { PairingScoped.store = saved }

    @Test fun eachComputerKeepsItsOwnModelAndEffort() {
        PairingScoped.set(PairingScoped.MODEL, "a", "openai:gpt")
        PairingScoped.set(PairingScoped.MODEL, "b", "anthropic:claude")
        PairingScoped.set(PairingScoped.EFFORT, "a", "high")
        assertEquals("openai:gpt", PairingScoped.get(PairingScoped.MODEL, "a"))
        assertEquals("anthropic:claude", PairingScoped.get(PairingScoped.MODEL, "b"))
        assertNull(PairingScoped.get(PairingScoped.EFFORT, "b"))
    }

    @Test fun theGlobalValuesMoveToTheComputerOnScreenOnce() {
        mem.map["composer.model"] = "openai:gpt"
        mem.map["composer.drafts"] = """{"t1":"half a thought"}"""
        mem.map["chat.outbox"] = """{"t1":[{"id":"optimistic-1","text":"hi","at":"2099-01-01T00:00:00Z"}]}"""
        mem.map["agents.workspace"] = "w2"
        PairingScoped.migrate("a")
        assertEquals("openai:gpt", PairingScoped.get(PairingScoped.MODEL, "a"))
        assertEquals("half a thought", ComposerDrafts.load("a", "t1"))
        assertEquals(listOf("optimistic-1"), SendOutbox.entries("a", "t1").map { it.id })
        assertEquals("w2", PairingScoped.get(PairingScoped.AGENT_WORKSPACE, "a"))
        // Gone from the global keys: no other computer can read them.
        for (k in PairingScoped.keys) assertFalse(k, mem.contains(k))
        assertNull(ComposerDrafts.load("b", "t1"))
        assertTrue(SendOutbox.entries("b", "t1").isEmpty())

        // A later launch on another computer moves nothing again.
        mem.map["composer.model"] = "stray"
        PairingScoped.migrate("b")
        assertNull(PairingScoped.get(PairingScoped.MODEL, "b"))
    }

    @Test fun migrationKeepsWhatTheComputerAlreadyHas() {
        mem.map["composer.model"] = "old"
        PairingScoped.set(PairingScoped.MODEL, "a", "new")
        PairingScoped.migrate("a")
        assertEquals("new", PairingScoped.get(PairingScoped.MODEL, "a"))
        assertNull(mem.map["composer.model"])
    }

    @Test fun nothingPairedMigratesNothing() {
        mem.map["composer.model"] = "m"
        PairingScoped.migrate(null)
        assertEquals("m", mem.map["composer.model"])
    }

    @Test fun theOutboxOfOneComputerIsNeverAnothersOwn() {
        SendOutbox.put("a", "t1", "o1", "for a")
        SendOutbox.put("b", "t1", "o2", "for b")
        assertEquals(listOf("for a"), SendOutbox.entries("a", "t1").map { it.text })
        assertEquals(listOf("for b"), SendOutbox.entries("b", "t1").map { it.text })
        SendOutbox.remove("b", "t1", "o1")
        assertEquals(1, SendOutbox.entries("a", "t1").size)
        SendOutbox.remove("a", "t1", "o1")
        assertTrue(SendOutbox.entries("a", "t1").isEmpty())
        assertNull("an empty outbox leaves no key", mem.map["chat.outbox.a"])
    }

    // A message sent from a new chat is on disk before the chat exists on the
    // computer; it follows the chat to its id (Discord: pancras.lu.xox).
    @Test fun theOutboxFollowsADraftToItsChat() {
        SendOutbox.put("a", "draft-1", "o1", "a long message")
        SendOutbox.rename("a", "draft-1", "t9")
        assertTrue(SendOutbox.entries("a", "draft-1").isEmpty())
        assertEquals(listOf("a long message"), SendOutbox.entries("a", "t9").map { it.text })
        SendOutbox.rename("a", "draft-2", "t9")
        assertEquals(listOf("o1"), SendOutbox.entries("a", "t9").map { it.id })
    }

    @Test fun aMessageLeftByASwitchIsHeldForItsComputer() {
        SendOutbox.put("a", "t1", "o1", "sent, unacknowledged")
        SendOutbox.hold("a", "t1", "o1", "sent, unacknowledged")
        SendOutbox.hold("a", "t2", "o2", "failed, waiting")
        SendOutbox.put("a", "t3", "o3", "killed app")
        assertEquals(setOf("t1", "t2"), SendOutbox.heldThreadIds("a"))
        assertTrue(SendOutbox.heldThreadIds("b").isEmpty())
        assertTrue(SendOutbox.entries("a", "t1").single().held)
        assertFalse(SendOutbox.entries("a", "t3").single().held)
    }

    @Test fun draftsAreKeptPerComputer() {
        ComposerDrafts.save("a", "t1", "on a")
        ComposerDrafts.save("b", "t1", "on b")
        assertEquals("on a", ComposerDrafts.load("a", "t1"))
        assertEquals("on b", ComposerDrafts.load("b", "t1"))
        ComposerDrafts.save("a", "t1", "  ")
        assertNull(ComposerDrafts.load("a", "t1"))
        assertEquals("on b", ComposerDrafts.load("b", "t1"))
    }

    @Test fun forgettingAComputerDropsOnlyItsState() {
        PairingScoped.set(PairingScoped.MODEL, "a", "m")
        ComposerDrafts.save("a", "t1", "x")
        ComposerDrafts.save("b", "t1", "y")
        PairingScoped.forget("a")
        assertNull(PairingScoped.get(PairingScoped.MODEL, "a"))
        assertNull(ComposerDrafts.load("a", "t1"))
        assertEquals("y", ComposerDrafts.load("b", "t1"))
    }
}
