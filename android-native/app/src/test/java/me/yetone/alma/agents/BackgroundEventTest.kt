package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class BackgroundEventTest {
    @Test fun parsesOmpAsyncResultEvents() {
        val agent = BackgroundEvent.parse("""Agent "Wave1Systemd" finished""")
        assertNotNull(agent)
        assertEquals(BackgroundEvent.Source.Agent, agent!!.source)
        assertEquals("Wave1Systemd", agent.title)
        assertEquals(BackgroundEvent.Outcome.Done, agent.outcome)
        assertNull(agent.exitCode)

        val taskFailed = BackgroundEvent.parse("""Background task "Send real-time Discord ack replies" failed""")
        assertNotNull(taskFailed)
        assertEquals(BackgroundEvent.Source.Task, taskFailed!!.source)
        assertEquals("Send real-time Discord ack replies", taskFailed.title)
        assertEquals(BackgroundEvent.Outcome.Failed, taskFailed.outcome)

        val cmdFailed = BackgroundEvent.parse("""Background command "xcodebuild" failed (exit code 2)""")
        assertNotNull(cmdFailed)
        assertEquals(BackgroundEvent.Source.Command, cmdFailed!!.source)
        assertEquals(BackgroundEvent.Outcome.Failed, cmdFailed.outcome)
        assertEquals(2, cmdFailed.exitCode)

        val stopped = BackgroundEvent.parse("""Background command "gh run watch" stopped""")
        assertNotNull(stopped)
        assertEquals(BackgroundEvent.Source.Command, stopped!!.source)
        assertEquals(BackgroundEvent.Outcome.Stopped, stopped.outcome)

        val matched = BackgroundEvent.parse("""Monitor "srv /ERROR/" matched 5 lines""")
        assertNotNull(matched)
        assertEquals(BackgroundEvent.Source.Monitor, matched!!.source)
        assertEquals("srv /ERROR/", matched.title)
        assertEquals(BackgroundEvent.Outcome.Ended, matched.outcome)
        assertEquals("matched 5 lines", matched.detail)
    }
    /** One subagent looked in on four times was four identical cards. */
    @Test fun supersededWaitingNotices() {
        fun item(id: String, kind: HerdrChatItem.Kind, text: String) =
            HerdrChatItem(id = id, kind = kind, text = text, images = emptyList(), tool = null, queued = false)
        val wait1 = """Agent "chunk 1" is waiting on its own background work"""
        val n = HerdrChatItem.Kind.Notice
        val items = listOf(
            item("w1", n, wait1),
            item("a1", HerdrChatItem.Kind.Assistant, "Still waiting."),
            item("w2", n, wait1),
            item("o1", n, """Agent "chunk 2" is waiting on its own background work"""),
            item("w3", n, wait1),
            item("c1", n, """Background command "chunk 1" completed (exit code 0)"""),
            item("d1", n, """Agent "chunk 3" finished"""),
            item("d2", n, """Agent "chunk 3" finished"""),
        )
        assertEquals(setOf("w1", "w2"), BackgroundEvent.superseded(items))
        assertEquals(emptySet<String>(), BackgroundEvent.superseded(items.take(1)))
        assertEquals(listOf("a1", "o1", "w3", "c1", "d1", "d2"), AgentChatGroup.grouping(items).map { it.items[0].id })
    }
}
