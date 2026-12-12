package me.yetone.alma.agents

import kotlinx.coroutines.runBlocking
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/** Retry and Edit on a sent message (AgentResend.kt), as the desktop's
 *  herdr/resend.go has them. */
class AgentResendTest {
    /** A clock the sleeps move on. */
    private class Clock {
        var now = 0L
        val sleeps = mutableListOf<Long>()
        suspend fun sleep(ms: Long) { sleeps += ms; now += ms }
    }

    @Test fun rewindErrorKeepsItsCode() {
        val busy = HerdrRewind.parseResult(409, JsonValue.parse("""{"error":{"code":"agent_busy","message":"agent is working"}}""")).exceptionOrNull()
        assertTrue(HerdrResend.busy(busy!!))
        assertEquals("The agent is working. Stop it, then rewind.", HerdrResend.errorText(busy))
        val other = HerdrRewind.parseResult(400, JsonValue.parse("""{"error":{"code":"no_checkpoint"}}""")).exceptionOrNull()!!
        assertFalse(HerdrResend.busy(other))
        assertFalse(HerdrResend.busy(HerdrRewindError(HerdrRewind.TOO_OLD)))
    }

    @Test fun notReadyIsTheAgentStarting() {
        assertTrue(HerdrResend.notReady(AgentError("agent is not ready", "agent_not_ready")))
        assertFalse(HerdrResend.notReady(AgentError("t13 is blocked (permission)", "agent_blocked")))
        assertFalse(HerdrResend.notReady(IllegalStateException("x")))
    }

    @Test fun offeredOnSentMessagesOnly() {
        assertTrue(HerdrResend.offered("u1", queued = false))
        assertFalse(HerdrResend.offered("sending-abc", queued = false))
        assertFalse(HerdrResend.offered("u1", queued = true))
    }

    @Test fun retriesWhileBusyThenSucceeds() = runBlocking {
        val clock = Clock()
        var calls = 0
        val got = HerdrResend.retrying(HerdrResend::busy, now = { clock.now }, sleep = clock::sleep) {
            calls += 1
            if (calls < 4) throw HerdrRewindError("busy", "agent_busy")
            "done"
        }
        assertEquals("done", got)
        assertEquals(4, calls)
        assertEquals(listOf(500L, 500L, 500L), clock.sleeps)
    }

    @Test fun givesUpAfterTheWait() = runBlocking {
        val clock = Clock()
        var calls = 0
        try {
            HerdrResend.retrying<Unit>(HerdrResend::busy, now = { clock.now }, sleep = clock::sleep) {
                calls += 1
                throw HerdrRewindError("busy", "agent_busy")
            }
            fail("expected the busy error")
        } catch (e: HerdrRewindError) {
            assertEquals("agent_busy", e.code)
        }
        // 15s in 0.5s steps: the first ask and one after each step.
        assertEquals(31, calls)
        assertEquals(HerdrResend.WAIT_MS, clock.now)
    }

    @Test fun otherErrorsAreNotAskedAgain() = runBlocking {
        val clock = Clock()
        var calls = 0
        try {
            HerdrResend.retrying<Unit>(HerdrResend::notReady, now = { clock.now }, sleep = clock::sleep) {
                calls += 1
                throw AgentError("gone", "pane_not_found")
            }
            fail("expected the error")
        } catch (e: AgentError) {
            assertEquals("pane_not_found", e.code)
        }
        assertEquals(1, calls)
        assertTrue(clock.sleeps.isEmpty())
    }

    @Test fun oneResendPerPane() {
        assertTrue(HerdrResend.begin("p-test"))
        assertFalse(HerdrResend.begin("p-test"))
        assertTrue(HerdrResend.begin("p-other"))
        HerdrResend.end("p-test")
        HerdrResend.end("p-other")
        assertTrue(HerdrResend.begin("p-test"))
        HerdrResend.end("p-test")
    }
}
