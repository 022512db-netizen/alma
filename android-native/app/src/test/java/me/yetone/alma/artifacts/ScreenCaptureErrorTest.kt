package me.yetone.alma.artifacts

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

class ScreenCaptureErrorTest {
    @Test fun codesFromNewerDesktops() {
        assertEquals(ScreenErrorKind.Timeout, ScreenCaptureError.kind("timeout", "Screen capture timed out"))
        assertEquals(ScreenErrorKind.Timeout, ScreenCaptureError.kind("connection_reset", "Screen capture was interrupted"))
        assertEquals(ScreenErrorKind.HelperDisconnected, ScreenCaptureError.kind("helper_disconnected", "x"))
        // Windows behind its lock screen: unlock it at the computer, in the phone's words.
        assertEquals(ScreenErrorKind.Locked, ScreenCaptureError.kind("locked", "Windows is showing its lock screen"))
        assertEquals(SCREEN_UNLOCK_AT_COMPUTER, ScreenCaptureError.text(ScreenErrorKind.Locked, "Windows is showing its lock screen"))
        assertEquals(ScreenErrorKind.Other, ScreenCaptureError.kind("permission_denied", "timed out"))
    }

    @Test fun messagesFromOlderDesktops() {
        assertEquals(
            ScreenErrorKind.HelperDisconnected,
            ScreenCaptureError.kind(null, "Screen capture failed: computer-use daemon disconnected."),
        )
        assertEquals(
            ScreenErrorKind.Timeout,
            ScreenCaptureError.kind(null, "Screen capture failed: computer-use shot_display timed out after 30000ms"),
        )
        assertEquals(ScreenErrorKind.Other, ScreenCaptureError.kind(null, "Display is asleep"))
    }

    @Test fun neverShowsTheHelpersOwnWords() {
        val kind = ScreenCaptureError.kind(null, "Screen capture failed: computer-use daemon disconnected.")
        val text = ScreenCaptureError.text(kind, "Screen capture failed: computer-use daemon disconnected.")!!
        assertFalse("daemon" in text)
        assertEquals("Display is asleep", ScreenCaptureError.text(ScreenErrorKind.Other, "Display is asleep"))
    }
}
