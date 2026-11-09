package me.yetone.alma.design

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class HardwareKeysTest {
    // android.view constants, spelled out: the unit-test android.jar has them
    // inlined, but the values are what Android sends.
    private val virtualKeyboard = -1 // KeyCharacterMap.VIRTUAL_KEYBOARD
    private val softKeyboard = 0x2 // KeyEvent.FLAG_SOFT_KEYBOARD

    @Test fun aPhysicalKeyboardsReturnIsHardware() {
        assertTrue(isHardwareKey(deviceId = 7, flags = 0, deviceIsVirtual = false))
    }

    @Test fun theSoftKeyboardsReturnIsNot() {
        // What an input method's sendDownUpKeyEvents sends.
        assertFalse(isHardwareKey(deviceId = virtualKeyboard, flags = softKeyboard, deviceIsVirtual = true))
        assertFalse(isHardwareKey(deviceId = virtualKeyboard, flags = 0, deviceIsVirtual = null))
        assertFalse(isHardwareKey(deviceId = 7, flags = softKeyboard, deviceIsVirtual = false))
        assertFalse(isHardwareKey(deviceId = 7, flags = 0, deviceIsVirtual = true))
    }
}
