package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** A reader scrolled up stays on what they read while the agent prints;
 *  back at the end, or a key sent, the live screen follows again (X: @Orz_C). */
class AgentScreenFollowTest {
    @Test fun aLeftScreenHoldsStillUntilResumed() {
        val feed = AgentScreenFeed()
        feed.apply("out 1\nout 2", null)
        assertTrue(feed.following)
        feed.leave()
        assertFalse(feed.following)
        feed.apply("out 2\nout 3", null)
        assertEquals("the reader's page doesn't slide under them", "out 1\nout 2", feed.shown)
        feed.resume()
        assertTrue(feed.following)
        assertEquals("out 2\nout 3", feed.shown)
    }

    @Test fun leavingTwiceKeepsTheFirstScreen() {
        val feed = AgentScreenFeed()
        feed.apply("a", null)
        feed.leave()
        feed.apply("b", null)
        feed.leave()
        assertEquals("a", feed.shown)
    }
}
