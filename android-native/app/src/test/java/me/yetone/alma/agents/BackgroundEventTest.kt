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
}
