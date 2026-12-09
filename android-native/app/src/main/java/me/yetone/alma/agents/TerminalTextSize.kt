package me.yetone.alma.agents

import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt

/** The size of a terminal's text on the phone, as iOS's TerminalTextSize:
 *  an agent's screen and the Terminal tab share it. A pinch sets it, and so
 *  do the screen's menu and Settings → Terminal. */
object TerminalTextSize {
    const val DEFAULTS_KEY = "agents.screen.fontSize"
    const val STANDARD = 13.0
    /** What a pinch, a step or Settings may set. */
    const val MIN = 8.0
    const val MAX = 24.0
    /** Shrink to Fit goes no smaller: a Mac's pane 200 columns wide drew at
     *  ~4 pt on a phone, too small to read (X: @Orz_C). Past it the screen
     *  pans sideways, as Original Width does. */
    const val FIT_FLOOR = 9.0

    fun clamped(size: Double): Double = if (!size.isFinite()) STANDARD else min(MAX, max(MIN, size))

    /** The size a pinch has reached from where it started. */
    fun pinched(base: Double, magnification: Double): Double = clamped(base * magnification)

    /** One step of Smaller / Larger: the next whole point that way. */
    fun stepped(size: Double, direction: Int): Double {
        val whole = size.roundToInt().toDouble()
        val next = if (direction > 0) (if (whole > size) whole else whole + 1) else (if (whole < size) whole else whole - 1)
        return clamped(next)
    }

    data class Fit(val size: Double, val clamped: Boolean)

    /** The size at which `columns` cells span `width`, a cell being
     *  `perPoint` wide at 1 pt; never under FIT_FLOOR. */
    fun fit(columns: Int, width: Double, perPoint: Double): Fit {
        if (width <= 0 || perPoint <= 0 || columns <= 0) return Fit(STANDARD, false)
        val exact = width / (columns * perPoint)
        if (exact > MAX) return Fit(MAX, false)
        return if (exact < FIT_FLOOR) Fit(FIT_FLOOR, true) else Fit(exact, false)
    }

    /** What a pinch on the screen does to the layout: a fitted screen goes
     *  to the pane's own width, starting from the size it was fitted at. */
    fun pinchStart(mode: TerminalWidthMode, size: Double, fitted: Double): Pair<TerminalWidthMode, Double> =
        if (mode == TerminalWidthMode.Fit) TerminalWidthMode.Original to clamped(fitted) else mode to clamped(size)
}
