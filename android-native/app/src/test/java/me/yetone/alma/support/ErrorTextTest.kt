package me.yetone.alma.support

import org.junit.Assert.assertEquals
import org.junit.Test
import java.io.IOException
import kotlin.coroutines.cancellation.CancellationException

/** A cancelled request reads as the dropped link it is, never as Kotlin's own English. */
class ErrorTextTest {
    @Test fun cancellationReadsAsReconnecting() {
        val want = "The connection was interrupted. Reconnecting…"
        assertEquals(want, ErrorText.of(CancellationException("StandaloneCoroutine was cancelled"), "fallback"))
        assertEquals(want, ErrorText.of(IOException("load failed", CancellationException("Job was cancelled")), "fallback"))
    }

    @Test fun otherErrorsKeepTheirMessage() {
        assertEquals("boom", ErrorText.of(IllegalStateException("boom"), "fallback"))
        assertEquals("fallback", ErrorText.of(IllegalStateException(), "fallback"))
    }
}
