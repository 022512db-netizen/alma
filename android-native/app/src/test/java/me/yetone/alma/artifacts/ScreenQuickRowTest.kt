package me.yetone.alma.artifacts

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The full-screen row's keys for the app in front, and which end of the
 *  picture shows above the keyboard as it comes up (as iOS's ScreenQuickRowTests). */
class ScreenQuickRowTest {
    @Test
    fun theAppInFrontPicksTheKeys() {
        assertEquals(ScreenQuickContext.Browser, ScreenQuickContext.of("com.google.Chrome", "Google Chrome"))
        assertEquals(ScreenQuickContext.Browser, ScreenQuickContext.of("com.apple.Safari", "Safari"))
        assertEquals(ScreenQuickContext.Browser, ScreenQuickContext.of(null, "Arc"))
        assertEquals(ScreenQuickContext.Terminal, ScreenQuickContext.of("com.mitchellh.ghostty", "Ghostty"))
        assertEquals(ScreenQuickContext.Terminal, ScreenQuickContext.of("com.apple.Terminal", "Terminal"))
        assertEquals(ScreenQuickContext.Other, ScreenQuickContext.of("com.openai.chat", "ChatGPT"))

        val browser = ScreenQuickKeys.groups(ScreenQuickContext.Browser, windows = false).flatten().map { it.key }
        assertEquals("back and forward first", listOf("cmd+[", "cmd+]"), browser.take(2))
        assertTrue(ScreenQuickKeys.groups(ScreenQuickContext.Terminal, windows = false).flatten().any { it.key == "ctrl+c" })
        assertTrue(ScreenQuickKeys.groups(ScreenQuickContext.Other, windows = false).flatten().any { it.key == "cmd+z" })
        // A Windows computer has no ⌘[ for back: its browser gets the everyday keys.
        assertEquals(
            ScreenQuickKeys.groups(ScreenQuickContext.Other, windows = true),
            ScreenQuickKeys.groups(ScreenQuickContext.Browser, windows = true),
        )
    }

    @Test
    fun theKeyboardShowsTheEndTheClickWasIn() {
        // A 1000-point picture with 600 of it in sight above the keyboard.
        assertTrue("no click: the bottom, where a chat's field is", ScreenQuick.showsBottom(null, 1000f, 600f))
        assertTrue("a field at the bottom", ScreenQuick.showsBottom(0.95f, 1000f, 600f))
        assertFalse("a field up top stays in sight", ScreenQuick.showsBottom(0.1f, 1000f, 600f))
        assertTrue("just above the keyboard's edge: the bottom", ScreenQuick.showsBottom(0.59f, 1000f, 600f))
    }
}
