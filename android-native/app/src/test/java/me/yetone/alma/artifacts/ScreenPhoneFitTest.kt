package me.yetone.alma.artifacts

import androidx.compose.ui.geometry.Size
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** "Fit to phone screen": what the phone tells the Mac, and when (iOS: ScreenPhoneFitTests). */
class ScreenPhoneFitTest {
    private val phone = Size(393f, 852f)

    @Test fun turnedOnAsksOnceForTheStageShape() {
        val f = ScreenPhoneFit()
        // The stage isn't laid out yet: nothing to ask for.
        assertNull(f.ask(on = true, offered = true))
        f.canvas = phone
        assertEquals(ScreenPhoneFit.Ask(phone), f.ask(on = true, offered = true))
        // Every status after it: asked already.
        assertNull(f.ask(on = true, offered = true))
        assertNull(f.ask(on = true, offered = true))
    }

    @Test fun turnedOffSaysSoOnceAndNeverIfItWasNeverOn() {
        val f = ScreenPhoneFit().apply { canvas = phone }
        assertNull(f.ask(on = false, offered = true))
        assertEquals(ScreenPhoneFit.Ask(phone), f.ask(on = true, offered = true))
        assertEquals(ScreenPhoneFit.Ask(null), f.ask(on = false, offered = true))
        assertNull(f.ask(on = false, offered = true))
    }

    @Test fun aNewSocketAsksAgain() {
        val f = ScreenPhoneFit().apply { canvas = phone }
        f.ask(on = true, offered = true)
        f.sent = null // reconnected: the Mac took the display away when the old socket went
        assertEquals(ScreenPhoneFit.Ask(phone), f.ask(on = true, offered = true))
    }

    @Test fun aMacThatCantIsNeverAsked() {
        val f = ScreenPhoneFit().apply { canvas = phone }
        assertNull(f.ask(on = true, offered = false))
        assertNull(f.sent)
    }

    @Test fun theKeyboardDoesNotReshapeTheMacsDisplay() {
        var c = ScreenPhoneFit.steady(null, Size(393.4f, 852f))
        assertEquals(phone, c)
        c = ScreenPhoneFit.steady(c, Size(393f, 520f)) // the keyboard came up
        assertEquals(phone, c)
        c = ScreenPhoneFit.steady(c, Size(852f, 393f)) // turned
        assertEquals(Size(852f, 393f), c)
    }

    @Test fun theOldShapeHoldsUntilAFrameOfTheNewOne() {
        val mac = Size(1512f, 982f)
        val vd = Size(786f, 1704f)
        assertTrue(ScreenPhoneFit.reshapes(mac, vd))
        assertFalse(ScreenPhoneFit.reshapes(mac, mac))
        assertFalse(ScreenPhoneFit.reshapes(Size.Zero, vd))
        assertFalse(ScreenPhoneFit.drawn(3024, 1964, vd))
        assertTrue(ScreenPhoneFit.drawn(1572, 3408, vd))
        assertTrue(ScreenPhoneFit.drawn(786, 1702, vd))
    }

    @Test fun theHelpersGivingUpIsSaidInThePhonesWords() {
        assertTrue(ScreenPhoneFit.reasonText("this Mac's screen is another app's virtual display (a remote-desktop tool's, perhaps); a display of Alma's beside it can make that app drop it").startsWith("The Mac's Alma is too old"))
        assertTrue(ScreenPhoneFit.reasonText("this Mac keeps making the phone's display its main one: put back beside the main display 3 times, undone each time (another app, such as a remote-desktop tool, rearranges the displays); the Mac's own display is shown").startsWith("Something on the Mac kept making"))
        assertTrue(ScreenPhoneFit.reasonText("display 7: CGVirtualDisplay failed").endsWith("CGVirtualDisplay failed"))
    }

    @Test fun thePageOnTopSaysTheShapeAndHandsItBack() {
        val f = ScreenPhoneFit()
        val tab = Any(); val page = Any()
        assertEquals(Size(393f, 640f), f.note(Size(393.2f, 640f), tab))
        assertEquals(Size(393f, 300f), f.note(Size(393f, 300f), page)) // the full page, picture over the pad
        // The tab's stage under it moving (the keyboard) changes nothing.
        assertNull(f.note(Size(393f, 600f), tab))
        assertEquals(Size(393f, 300f), f.canvas)
        // The page closed: the tab's shape, as it is now.
        assertEquals(Size(393f, 600f), f.drop(page))
    }

    @Test fun aStageUnderThePageTellsNothing() {
        val f = ScreenPhoneFit()
        val tab = Any(); val page = Any()
        f.note(Size(393f, 640f), tab)
        f.drop(tab) // the page came up over it
        assertEquals(Size(466f, 500f), f.note(Size(466f, 500f), page))
        assertNull(f.drop(page)) // nothing left to say
        assertEquals(Size(393f, 640f), f.note(Size(393f, 640f), tab))
    }

    @Test fun tinyRoomsAreIgnored() {
        val f = ScreenPhoneFit()
        assertNull(f.note(Size(99f, 640f), Any()))
        assertNull(f.canvas)
    }

    @Test fun foldingOverAndOverWaitsForTheHandToRest() {
        val f = ScreenPhoneFit()
        assertEquals(ScreenPhoneFit.CALM_HOLD_MS, f.hold(0))
        assertEquals(ScreenPhoneFit.CALM_HOLD_MS, f.hold(1000))
        assertEquals(ScreenPhoneFit.BUSY_HOLD_MS, f.hold(2000))
        assertEquals(ScreenPhoneFit.BUSY_HOLD_MS, f.hold(3000))
        // Rested past the window: a moment again.
        assertEquals(ScreenPhoneFit.CALM_HOLD_MS, f.hold(20000))
    }
}
