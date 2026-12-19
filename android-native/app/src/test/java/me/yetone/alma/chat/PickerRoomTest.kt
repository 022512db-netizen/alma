package me.yetone.alma.chat

import androidx.compose.ui.unit.dp
import org.junit.Assert.assertEquals
import org.junit.Test

// The `/` and `@` lists fit above the keyboard (Discord: TheSiren): with
// the keyboard up their cap is what is left of the window, so the first
// rows stay on screen and the list scrolls inside.
class PickerRoomTest {
    @Test fun portraitWithoutKeyboardKeepsTheCap() {
        assertEquals(300.dp, pickerRoom(300.dp, window = 860.dp, ime = 0.dp, statusBar = 32.dp))
    }

    @Test fun portraitKeyboardShrinksTheList() {
        // 860 − 330 − 32 − 190 = 308: still the cap; a taller keyboard cuts in.
        assertEquals(300.dp, pickerRoom(300.dp, window = 860.dp, ime = 330.dp, statusBar = 32.dp))
        assertEquals(208.dp, pickerRoom(300.dp, window = 860.dp, ime = 430.dp, statusBar = 32.dp))
    }

    @Test fun landscapeKeyboardLeavesTwoRows() {
        assertEquals(PICKER_MIN, pickerRoom(320.dp, window = 400.dp, ime = 220.dp, statusBar = 24.dp))
    }
}
