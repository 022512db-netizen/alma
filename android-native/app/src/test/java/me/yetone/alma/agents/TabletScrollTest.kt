package me.yetone.alma.agents

import me.yetone.alma.artifacts.TerminalWheelScroll
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** Tablet/desktop-pointer wheel & trackpad scrolling regressions (X: @punk2sang). */
class TabletScrollTest {
    @Test fun agentScreenWheelAccumulatesFractionalTrackpadDeltas() {
        var carry = 0f
        val emitted = mutableListOf<Int>()
        // Smooth trackpad scrolling up emits small negative scrollDelta.y slices.
        repeat(4) {
            val (turns, next) = AgentScreenWheel.step(carry, -0.35f)
            carry = next
            if (turns != 0) emitted.add(turns)
        }
        // 4 * -0.35 = -1.40 -> 1 upward turn (-1), carry -0.40.
        assertEquals(listOf(-1), emitted)
        assertEquals(-0.4f, carry, 0.001f)
    }

    @Test fun agentScreenWheelHandlesDiscreteMouseNotchesAndIgnoresNonFinite() {
        val (upTurns, upCarry) = AgentScreenWheel.step(0f, -1f)
        assertEquals(-1, upTurns)
        assertEquals(0f, upCarry, 0.001f)

        val (downTurns, downCarry) = AgentScreenWheel.step(0f, 2f)
        assertEquals(2, downTurns)
        assertEquals(0f, downCarry, 0.001f)

        val (nanTurns, nanCarry) = AgentScreenWheel.step(0.25f, Float.NaN)
        assertEquals(0, nanTurns)
        assertEquals(0.25f, nanCarry, 0.001f)
    }

    @Test fun terminalWheelScrollUpProducesNegativeDy() {
        // Android AXIS_VSCROLL > 0 means scrolling up toward older scrollback,
        // which maps to negative scrollYPx / negative wheelCarry in TerminalHostView.
        val (dx, dy) = TerminalWheelScroll.deltaPx(hScroll = 0f, vScroll = 1f, cellW = 10f, cellH = 20f)
        assertEquals(0f, dx, 0.001f)
        assertTrue("upward wheel must yield negative dy", dy < 0f)
        assertEquals(-60f, dy, 0.001f)
    }

    @Test fun terminalWheelScrollDownProducesPositiveDy() {
        val (dx, dy) = TerminalWheelScroll.deltaPx(hScroll = -1f, vScroll = -1f, cellW = 10f, cellH = 20f)
        assertEquals(-30f, dx, 0.001f)
        assertEquals(60f, dy, 0.001f)
    }
}
