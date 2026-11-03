package me.yetone.alma.artifacts

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ScreenKeysTest {
    @Test fun modifierTapCyclesOnceLockedOff() {
        var m = ScreenModifiers().tap(ScreenModifier.Cmd)
        assertEquals(ScreenModifiers.Hold.Once, m.hold(ScreenModifier.Cmd))
        m = m.tap(ScreenModifier.Cmd)
        assertEquals(ScreenModifiers.Hold.Locked, m.hold(ScreenModifier.Cmd))
        m = m.tap(ScreenModifier.Cmd)
        assertFalse(m.isActive)
    }

    @Test fun consumeKeepsOnlyLocked() {
        val m = ScreenModifiers().tap(ScreenModifier.Shift).tap(ScreenModifier.Ctrl).tap(ScreenModifier.Ctrl).consume()
        assertEquals(setOf(ScreenModifier.Ctrl), m.held)
    }

    @Test fun joinOrdersModifiers() {
        assertEquals("cmd+shift+left", RemoteKeyMap.join("shift+left", setOf(ScreenModifier.Cmd)))
        assertEquals("cmd+ctrl+opt+shift+a", RemoteKeyMap.join("a", ScreenModifier.entries.toSet()))
        assertEquals("Enter", RemoteKeyMap.join("Enter", emptySet()))
    }

    @Test fun charactersBecomeCombos() {
        assertEquals("cmd+c", RemoteKeyMap.comboForCharacter('c', setOf(ScreenModifier.Cmd)))
        assertEquals("cmd+shift+c", RemoteKeyMap.comboForCharacter('C', setOf(ScreenModifier.Cmd)))
        assertEquals("ctrl+shift+1", RemoteKeyMap.comboForCharacter('!', setOf(ScreenModifier.Ctrl)))
        assertEquals("cmd+space", RemoteKeyMap.comboForCharacter(' ', setOf(ScreenModifier.Cmd)))
        assertNull(RemoteKeyMap.comboForCharacter('中', setOf(ScreenModifier.Cmd)))
    }

    @Test fun keyCodesHaveNames() {
        assertEquals("a", RemoteKeyMap.name(android.view.KeyEvent.KEYCODE_A))
        assertEquals("f12", RemoteKeyMap.name(android.view.KeyEvent.KEYCODE_F12))
        assertEquals("forwarddelete", RemoteKeyMap.name(android.view.KeyEvent.KEYCODE_FORWARD_DEL))
        assertNull(RemoteKeyMap.name(android.view.KeyEvent.KEYCODE_SHIFT_LEFT))
        assertTrue(RemoteKeyMap.name(android.view.KeyEvent.KEYCODE_7) == "7")
    }
}
