package me.yetone.alma.personal

import me.yetone.alma.app.ConnectionStatus
import org.junit.Assert.*
import org.junit.Test

/**
 * A routed message Alma only told you about ("设备报警通知", a Discord
 * channel) is a run that finished with no thread: nothing to open, so no
 * chip, rather than a grey "Unavailable" under every one (Discord:
 * tangcuyu). Mirrors iOS PersonalSessionChipTests.
 */
class PersonalSessionChipStateTest {
    private val runOnly = PersonalSessionRef(threadId = null, runId = "r1", title = "yetone (#bug-report)", noticeStatus = "done")
    private val named = PersonalSessionRef(threadId = "t9", runId = "r1", title = "work", noticeStatus = "running")

    private fun state(ref: PersonalSessionRef, loaded: Boolean = true, gone: Boolean = false, status: ConnectionStatus = ConnectionStatus.Online) =
        PersonalSessionChipState.resolve(ref, null, loaded, gone, PersonalSessionChipState.Pane.Unknown, status)

    @Test
    fun aRunWithNothingToOpenShowsNoChip() {
        assertEquals(PersonalSessionChipState.Unavailable, state(runOnly))
        assertFalse(state(runOnly).shows)
        assertFalse(state(runOnly, loaded = false, gone = true).shows)
        // Not asked yet: nothing until the list answers.
        assertEquals(PersonalSessionChipState.Resolving, state(runOnly, loaded = false))
        assertFalse(state(runOnly, loaded = false).shows)
    }

    @Test
    fun aChipThatOpensOrExplainsStillShows() {
        assertEquals(PersonalSessionChipState.Open("t9"), state(named))
        assertTrue(state(named).shows)
        assertTrue(state(named, status = ConnectionStatus.Connecting).shows)
        assertTrue(PersonalSessionChipState.OpenAgent("w1:p2").shows)
    }
}
