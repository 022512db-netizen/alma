// Whether a key event came from a physical keyboard. The on-screen keyboard
// sends some keys (Enter, Backspace) as key events too, so a field that gives
// Return a meaning of its own (send) must tell the two apart: a soft
// keyboard's Return breaks the line.

package me.yetone.alma.design

import android.view.KeyCharacterMap
import androidx.compose.ui.input.key.KeyEvent
import android.view.KeyEvent as AKeyEvent

/** The rule, on plain values so it runs in a unit test. */
fun isHardwareKey(deviceId: Int, flags: Int, deviceIsVirtual: Boolean?): Boolean =
    deviceId != KeyCharacterMap.VIRTUAL_KEYBOARD &&
        flags and AKeyEvent.FLAG_SOFT_KEYBOARD == 0 &&
        deviceIsVirtual != true

fun AKeyEvent.isFromHardwareKeyboard(): Boolean =
    isHardwareKey(deviceId, flags, device?.isVirtual)

val KeyEvent.isFromHardwareKeyboard: Boolean
    get() = nativeKeyEvent.isFromHardwareKeyboard()
