package me.yetone.alma.artifacts

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** "Privacy screen": when the phone asks the computer for it, and what the
 *  switch shows (iOS: ScreenPrivacyScreenTests). */
class ScreenPrivacyTest {
    private fun field(text: String): String? = JsonValue.parse(text)!!["privacyScreen"]?.string

    @Test fun theStatusFieldIsReadAsItComes() {
        assertEquals("dismissed", field("""{"type":"status","privacyScreen":"dismissed"}"""))
        assertNull(field("""{"type":"status","bound":true}"""))
        // An unknown value is a computer the phone can't follow: no switch.
        assertEquals(null to false, ScreenPrivacy().status("sideways", choice = true))
    }

    @Test fun askedOncePerSocketWhenTheChoiceIsOn() {
        val p = ScreenPrivacy()
        // An older computer: no field, nothing said, still waiting.
        assertEquals(null to false, p.status(null, choice = true))
        assertEquals("off" to true, p.status("off", choice = true))
        assertEquals("on" to false, p.status("on", choice = true))
        assertEquals("off" to false, p.status("off", choice = true))
        // A new socket: asked again.
        p.reconnected()
        assertEquals("off" to true, p.status("off", choice = true))
    }

    @Test fun liftedAtTheComputerStaysLiftedAcrossAReconnect() {
        val p = ScreenPrivacy()
        assertEquals("dismissed" to false, p.status("dismissed", choice = true))
        p.reconnected()
        assertEquals("dismissed" to false, p.status("dismissed", choice = true))
        // Turned on again on the phone: the switch sends, and reads on.
        assertEquals("on", p.flipped("dismissed", on = true))
        assertTrue(p.asked)
    }

    @Test fun neverAskedWhenOffOrUnsupported() {
        val p = ScreenPrivacy()
        assertEquals("off" to false, p.status("off", choice = false))
        // Turned on later: the switch sends itself, not the next status.
        assertEquals("off" to false, p.status("off", choice = true))
        p.reconnected()
        assertEquals("unsupported" to false, p.status("unsupported", choice = true))
        assertEquals("unsupported", p.flipped("unsupported", on = true))
        assertNull(p.flipped(null, on = true))
    }

    @Test fun theSwitchShowsOnlyWhenOfferedAndReadsOffWhileLifted() {
        assertFalse(ScreenPrivacy.offered(null))
        assertFalse(ScreenPrivacy.offered("unsupported"))
        assertTrue(ScreenPrivacy.offered("off"))
        assertTrue(ScreenPrivacy.offered("dismissed"))
        assertTrue(ScreenPrivacy.shownOn(true, "on"))
        assertFalse(ScreenPrivacy.shownOn(true, "dismissed"))
        assertFalse(ScreenPrivacy.shownOn(false, "on"))
    }
}
