package me.yetone.alma.chat

import me.yetone.alma.chat.LoadPolicy.Action
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * Discord (Android, relay over a cellular VPN): after a reconnect the chat
 * spun for half a minute. Its first load was cancelled after 7 s, then after
 * 10 s, by the link coming back, the app resuming and the page re-attaching,
 * each starting the 40-message page over from nothing.
 */
class LoadPolicyTest {
    @Test fun aComebackKeepsTheFirstLoadOnItsWay() {
        assertEquals(Action.Keep, LoadPolicy.onAsk(jobActive = true))
        assertEquals(Action.Start, LoadPolicy.onAsk(jobActive = false))
    }

    @Test fun aReconnectKeepsTheFirstLoadAndAsksNoSecondPage() {
        assertEquals(Action.Keep, LoadPolicy.onResync(loaded = false, jobActive = true))
        assertEquals(Action.Start, LoadPolicy.onResync(loaded = false, jobActive = false))
    }

    @Test fun aLoadedChatCatchesUpAfterTheRefetchOnItsWay() {
        assertEquals(Action.FollowUp, LoadPolicy.onResync(loaded = true, jobActive = true))
        assertEquals(Action.Start, LoadPolicy.onResync(loaded = true, jobActive = false))
    }

    /** The three comebacks of one reconnect, in the order the log showed
     *  them: none of them may restart the first load. */
    @Test fun oneReconnectRestartsNothing() {
        var starts = 0
        var active = false
        fun ask(a: Action) { if (a == Action.Start) { starts += 1; active = true } }
        ask(LoadPolicy.onAsk(active)) // the page opens
        ask(LoadPolicy.onResync(loaded = false, jobActive = active)) // sync_connected
        ask(LoadPolicy.onAsk(active)) // connectionGeneration
        ask(LoadPolicy.onAsk(active)) // resume after bootstrap
        assertEquals(1, starts)
    }
}
