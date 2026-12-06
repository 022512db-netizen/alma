package me.yetone.alma.relay

import me.yetone.alma.networking.DeliveryUnknown
import me.yetone.alma.networking.isLinkDrop
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.SocketException
import kotlin.coroutines.cancellation.CancellationException

/** Port of LinkDropTests.swift: every drop says why, kept for the Mac's log. */
class LinkDropJournalTest {
    @Test fun closedSocketCauses() {
        assertEquals(LinkDropCause.ServerClosed to "close 1012 Desktop reconnected", LinkDropCause.ofClosedSocket(1012, "Desktop reconnected", false))
        assertEquals(LinkDropCause.SocketError, LinkDropCause.ofClosedSocket(1006, "", false).first)
        assertEquals(LinkDropCause.NetworkChange, LinkDropCause.ofClosedSocket(-1, "", true).first)
    }

    @Test fun journalKeepsOutagesUntilTheMacHasThem() {
        val j = LinkDropJournal(persist = false)
        fun drop(c: LinkDropCause) = LinkDrop(1_795_000_000_000, c, "d", "relay", 312.44, "wifi")
        j.record(drop(LinkDropCause.Heartbeat))
        j.record(drop(LinkDropCause.RouteSwitch))
        j.record(drop(LinkDropCause.Client))
        j.record(drop(LinkDropCause.ServerClosed))
        assertEquals(listOf(LinkDropCause.Heartbeat, LinkDropCause.ServerClosed), j.drops.map { it.cause })

        val body = JsonValue.parse(j.body("Pixel 9"))!!
        assertEquals("Pixel 9", body["device"]?.string)
        val first = body["drops"]?.array?.first()!!
        assertEquals("heartbeat", first["cause"]?.string)
        assertEquals(312.4, first["lived"]?.double!!, 0.0001)
        assertEquals("2026-11-18T11:06:40Z", first["at"]?.string)

        j.reported(setOf(j.drops.first().id))
        assertEquals(listOf(LinkDropCause.ServerClosed), j.drops.map { it.cause })
        repeat(LinkDropJournal.LIMIT + 5) { j.record(drop(LinkDropCause.SocketError)) }
        assertEquals(LinkDropJournal.LIMIT, j.drops.size)
    }

    @Test fun linkDropErrors() {
        assertTrue(CancellationException("x").isLinkDrop)
        assertTrue(RelayError.Closed("Relay tunnel closed").isLinkDrop)
        assertTrue(RelayError.Unsent("Switching connection route").isLinkDrop)
        assertTrue(DeliveryUnknown("x").isLinkDrop)
        assertTrue(RuntimeException("wrapped", SocketException("reset")).isLinkDrop)
        assertFalse(RelayError.PairingReplaced().isLinkDrop)
        assertFalse(IllegalStateException("boom").isLinkDrop)
    }

    @Test fun backgroundOpenedLinksClassifyAsSuspended() {
        AppPresence.becameActive()
        try {
            val fg = AppPresence.capture()
            assertFalse(AppPresence.wasBackgrounded(fg))

            AppPresence.wentToBackground()
            val n = AppPresence.backgroundings
            AppPresence.wentToBackground()
            assertEquals(n, AppPresence.backgroundings)
            assertTrue(AppPresence.wasBackgrounded(fg))

            val bg = AppPresence.capture()
            assertTrue(AppPresence.wasBackgrounded(bg))
            assertEquals(LinkDropCause.Suspended, LinkDropCause.ofClosedSocket(1006, "", false, backgrounded = true).first)
            assertEquals(LinkDropCause.ServerClosed, LinkDropCause.ofClosedSocket(1012, "x", false, backgrounded = true).first)
            assertEquals(LinkDropCause.NetworkChange, LinkDropCause.ofClosedSocket(1006, "", true, backgrounded = true).first)

            AppPresence.becameActive()
            assertTrue(AppPresence.wasBackgrounded(bg))
            assertFalse(AppPresence.wasBackgrounded(AppPresence.capture()))
        } finally {
            AppPresence.becameActive()
        }
    }

    @Test fun safeReadRetriesWithoutDeliveryUnknown() = kotlinx.coroutines.runBlocking {
        var tries = 0
        val r = me.yetone.alma.networking.deliverAcrossDrops(
            keyed = false,
            windowMs = 1_000,
            backoffMs = 1,
            safe = true,
            log = {},
            connect = {},
        ) {
            tries += 1
            if (tries <= 2) throw RelayError.Closed("dropped")
            me.yetone.alma.networking.HttpResponse(200, emptyMap(), "ok".toByteArray())
        }
        assertEquals(200, r.status)
        assertEquals(3, tries)
        assertFalse(r.interrupted)
        assertTrue(me.yetone.alma.networking.AlmaApi.isImmutable("/api/herdr/image/9852a80360f3ac39b508a20d0cccc8f2.jpg"))
        assertFalse(me.yetone.alma.networking.AlmaApi.isImmutable("/api/herdr/image/9852a80360f3ac39b508a20d0cccc8f2.jpg?v=1"))
    }
}
