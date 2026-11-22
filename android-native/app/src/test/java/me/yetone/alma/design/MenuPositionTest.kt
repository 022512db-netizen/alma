package me.yetone.alma.design

import androidx.compose.ui.Alignment
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import org.junit.Assert.assertEquals
import org.junit.Test

class MenuPositionTest {
    private val window = IntSize(1000, 2000)
    private val bleed = 40
    private val gap = 8
    // A 700px-tall panel in its 40px shadow margin.
    private val popup = IntSize(330, 780)

    private fun place(anchor: IntRect, upward: Boolean = false, offsetY: Int = 48 - bleed) =
        MenuPosition(if (upward) Alignment.BottomEnd else Alignment.TopEnd, IntOffset(28, offsetY), bleed, gap, upward)
            .calculatePosition(anchor, window, LayoutDirection.Ltr, popup)

    @Test fun roomBelowOpensDown() {
        val y = place(IntRect(0, 200, 1000, 252)).y
        assertEquals(200 + 48 - bleed, y)
    }

    @Test fun lowPickerOpensUpAboveItsRow() {
        // The sheet's Start row near the bottom: down would end past 2000.
        val anchor = IntRect(0, 1700, 1000, 1752)
        val y = place(anchor).y
        // The panel's bottom sits `gap` above the row.
        assertEquals(anchor.top - gap, y + popup.height - bleed)
    }

    @Test fun noRoomEitherWayStaysInWindow() {
        val tall = IntSize(330, 2400)
        val p = MenuPosition(Alignment.TopEnd, IntOffset(0, 0), bleed, gap, false)
            .calculatePosition(IntRect(0, 900, 1000, 952), window, LayoutDirection.Ltr, tall)
        assertEquals(gap - bleed, p.y)
    }

    @Test fun upwardOffTheTopOpensDown() {
        val anchor = IntRect(0, 100, 1000, 152)
        val y = place(anchor, upward = true, offsetY = bleed).y
        assertEquals(anchor.bottom + gap, y + bleed)
    }

    @Test fun heldInsideTheWindowSideways() {
        val p = MenuPosition(Alignment.TopStart, IntOffset(-400, 0), bleed, gap, false)
            .calculatePosition(IntRect(100, 200, 300, 252), window, LayoutDirection.Ltr, popup)
        assertEquals(gap - bleed, p.x)
    }
}
