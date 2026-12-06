// The composer's bar (iOS ComposerBarLayout.swift). As a pill: the leading
// button (+) on the left, then the field, then the other buttons on the
// right, bottoms aligned (Discord: Alex). As a card: the field
// across the whole width, and under it the leading button (+) on the left,
// the rest on the right. The same views either way, so the field keeps its
// focus and the change animates as a move.

package me.yetone.alma.chat

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.TweenSpec
import androidx.compose.animation.core.tween
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.layoutId
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.design.Motion
import kotlin.math.roundToInt

object ComposerBarLayout {
    /** Marks the button that sits on the left of the card's lower row. */
    const val LEADING = "composerBar.leading"

    /** The pill's corner and the card's. */
    val pillRadius = 26.dp
    val cardRadius = 22.dp

    /** Whether [text] needs more than one line of the pill whose bar is
     *  [barWidth] dp wide (or holds a line break): then the bar is a card.
     *  [lines] counts the lines [text] takes at a width in dp. */
    fun wraps(text: String, barWidth: Float, lines: (String, Float) -> Int): Boolean {
        if (text.isEmpty() || barWidth <= 0f) return false
        if ('\n' in text) return true
        // The pill's field: the bar less its padding, + and send, and the field's own inset.
        val width = barWidth - 16 - 36 - 36 - 4 - 4
        if (width <= 40f) return false
        return lines(text, width) > 1
    }

    /** iOS: `.timingCurve(0.23, 1, 0.32, 1, duration: 0.28)`, or a
     *  0.15s ease-out with Reduce Motion. Out, not in-out: a send collapses
     *  the card as the field clears (an in-out start barely moved it for the
     *  first 100ms, a tall empty card). */
    fun <T> spec(reduceMotion: Boolean): TweenSpec<T> =
        if (reduceMotion) tween(150, easing = Motion.enter) else tween(280, easing = Motion.enter)
}

private fun lerp(a: Int, b: Int, t: Float) = (a + (b - a) * t).roundToInt()

/** The bar's children: the field first, then the buttons in order; those
 *  marked `Modifier.layoutId(ComposerBarLayout.LEADING)` go on the left,
 *  bottom-left as a card. */
@Composable
fun ComposerBar(
    card: Boolean,
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    val reduce = LocalReduceMotion.current
    val p = remember { Animatable(if (card) 1f else 0f) }
    LaunchedEffect(card) { p.animateTo(if (card) 1f else 0f, ComposerBarLayout.spec(reduce)) }
    Layout(content, modifier) { measurables, constraints ->
        val t = p.value
        val spacing = 2.dp.roundToPx()
        val rowGap = 2.dp.roundToPx()
        val field = measurables.firstOrNull() ?: return@Layout layout(constraints.minWidth, constraints.minHeight) {}
        val width = if (constraints.hasBoundedWidth) constraints.maxWidth else 320.dp.roundToPx()
        // The right side's at their own size; then the leading ones left to
        // right (+, then a conversation's tools), each given what room is
        // left, so a long model name ends in an ellipsis instead of running
        // under send.
        val rest = measurables.drop(1)
        val trailing = rest.filter { it.layoutId != ComposerBarLayout.LEADING }.associateWith { it.measure(Constraints()) }
        var room = (width - trailing.values.sumOf { it.width + spacing }).coerceAtLeast(0)
        val leading = rest.filter { it.layoutId == ComposerBarLayout.LEADING }.associateWith { m ->
            m.measure(Constraints(maxWidth = room)).also { room = (room - it.width - spacing).coerceAtLeast(0) }
        }
        val buttons = rest.map { it to (trailing[it] ?: leading.getValue(it)) }
        val buttonsHeight = buttons.maxOfOrNull { it.second.height } ?: 0
        val taken = buttons.sumOf { it.second.width + spacing }
        // The field's width moves with the rest, from the pill's to the card's.
        val fieldWidth = lerp((width - taken).coerceAtLeast(0), width, t)
        val f = field.measure(Constraints.fixedWidth(fieldWidth))
        val pillHeight = maxOf(f.height, buttonsHeight)
        val cardHeight = f.height + if (buttons.isEmpty()) 0 else rowGap + buttonsHeight
        val height = lerp(pillHeight, cardHeight, t).coerceIn(constraints.minHeight, constraints.maxHeight)
        val lead = buttons.filter { it.first.layoutId == ComposerBarLayout.LEADING }.sumOf { it.second.width + spacing }
        layout(width, height) {
            f.place(lerp(lead, 0, t), lerp(pillHeight - f.height, 0, t))
            // The leading ones from the left either way; the rest right to left.
            var left = 0
            for ((m, b) in buttons) {
                if (m.layoutId != ComposerBarLayout.LEADING) continue
                b.place(left, height - b.height)
                left += b.width + spacing
            }
            var x = width
            for ((m, b) in buttons.reversed()) {
                if (m.layoutId == ComposerBarLayout.LEADING) continue
                x -= b.width
                b.place(x, height - b.height)
                x -= spacing
            }
        }
    }
}
