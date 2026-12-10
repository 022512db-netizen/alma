package me.yetone.alma.chat

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class StreamSpeedTest {
    @Test fun estimatesCjkAndLatin() {
        assertEquals(2.0, StreamSpeed.tokens("你好"), 0.001)
        assertEquals(2.0, StreamSpeed.tokens("abcdefgh"), 0.001)
    }

    @Test fun rateOverTheWindowAndNoneWhenQuiet() {
        val s = StreamSpeed()
        assertNull(s.rate(0))
        s.note("你好你好你好你好你好", now = 1_000) // 10 tokens
        assertNull(s.rate(1_100)) // too young to say
        s.note("你好你好你好你好你好", now = 2_000)
        assertEquals(20.0, s.rate(2_000)!!, 0.001) // 20 tokens over 1 s
        assertEquals(10.0, s.rate(3_000)!!, 0.001)
        assertNull(s.rate(5_500)) // a tool running: no text for 3 s
        s.note("ab", now = 9_000)
        assertNull(s.rate(9_100)) // a new burst starts over
    }
}
