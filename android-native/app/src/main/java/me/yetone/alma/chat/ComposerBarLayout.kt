// The composer's bar (iOS ComposerBarLayout.swift). As a pill (Alma's own
// chat, at every length of the draft): the leading button (+) on the left,
// then the field, then the other buttons on the right, bottoms aligned
// (Discord: Alex), so a longer draft only makes the field taller. As a card
// (a conversation, always): the field across the whole width, and under it
// the leading buttons on the left, the rest on the right. The same views
// either way, so the field keeps its focus and the change animates as a move.

package me.yetone.alma.chat

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.TweenSpec
import androidx.compose.animation.core.tween
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.layoutId
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.design.Motion
import kotlin.math.roundToInt

object ComposerBarLayout {
    /** Marks the button that sits on the left of the card's lower row. */
    const val LEADING = "composerBar.leading"

    /** A leading button that, as a card, takes a line of its own above the
     *  row rather than be cut short in it: the model, whose whole name a
     *  router's long ones ("deepseek-ai/DeepSeek-V3.2-Exp", and where it
     *  comes from) lost to the row's ellipsis (iOS OwnLine; X: @iamforu_). */
    const val OWN_LINE = "composerBar.ownLine"

    /** The pill's corner and the card's. */
    val pillRadius = 26.dp
    val cardRadius = 22.dp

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
        // left, so a long label ends in an ellipsis instead of running under
        // send. The model's name, as a card, goes on a line of its own
        // instead when the row has less room than it asks for.
        val rest = measurables.drop(1)
        fun leads(m: Measurable) = m.layoutId == ComposerBarLayout.LEADING || m.layoutId == ComposerBarLayout.OWN_LINE
        val trailing = rest.filter { !leads(it) }.associateWith { it.measure(Constraints()) }
        var room = (width - trailing.values.sumOf { it.width + spacing }).coerceAtLeast(0)
        val own = if (card) rest.firstOrNull { it.layoutId == ComposerBarLayout.OWN_LINE } else null
        val leading = rest.filter { leads(it) && it !== own }.associateWith { m ->
            m.measure(Constraints(maxWidth = room)).also { room = (room - it.width - spacing).coerceAtLeast(0) }
        }.toMutableMap()
        val wrapped = own != null && own.maxIntrinsicWidth(Constraints.Infinity) > room
        if (own != null) leading[own] = own.measure(Constraints(maxWidth = if (wrapped) width else room))
        val buttons = rest.map { it to (trailing[it] ?: leading.getValue(it)) }
        val ownLine = buttons.firstOrNull { wrapped && it.first === own }?.second
        val row = buttons.filter { it.second !== ownLine }
        val buttonsHeight = row.maxOfOrNull { it.second.height } ?: 0
        val taken = row.sumOf { it.second.width + spacing }
        // The field's width moves with the rest, from the pill's to the card's.
        val fieldWidth = lerp((width - taken).coerceAtLeast(0), width, t)
        val f = field.measure(Constraints.fixedWidth(fieldWidth))
        val pillHeight = maxOf(f.height, buttonsHeight)
        val cardHeight = f.height + (if (row.isEmpty()) 0 else rowGap + buttonsHeight) + (ownLine?.let { rowGap + it.height } ?: 0)
        val height = lerp(pillHeight, cardHeight, t).coerceIn(constraints.minHeight, constraints.maxHeight)
        val lead = row.filter { leads(it.first) }.sumOf { it.second.width + spacing }
        layout(width, height) {
            val fieldY = lerp(pillHeight - f.height, 0, t)
            f.place(lerp(lead, 0, t), fieldY)
            ownLine?.place(0, fieldY + f.height + rowGap)
            // The leading ones from the left either way; the rest right to left.
            var left = 0
            for ((m, b) in row) {
                if (!leads(m)) continue
                b.place(left, height - b.height)
                left += b.width + spacing
            }
            var x = width
            for ((m, b) in row.reversed()) {
                if (leads(m)) continue
                x -= b.width
                b.place(x, height - b.height)
                x -= spacing
            }
        }
    }
}
