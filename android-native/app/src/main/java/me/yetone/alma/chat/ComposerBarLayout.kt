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

    /** A leading button that, as a card, takes the room the row has left:
     *  the model, whose name wraps to a second line or ends in an ellipsis
     *  rather than leave the row. A line of its own between the field and
     *  the row read as a stray (iOS Flexible; X: @iamforu_, then the owner). */
    const val FLEXIBLE = "composerBar.flexible"

    /** A leading button that gives up its words first when the FLEXIBLE one
     *  has too little room: reasoning effort, down to its glyph (it is
     *  measured a pixel narrower than it asks, see `FitsOrGlyph`). */
    const val YIELDS = "composerBar.yields"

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
        // send. As a card, when the model (FLEXIBLE) has less room than it
        // asks for, effort (YIELDS) gives up its label first, and the model
        // takes what is left last, wrapping in the row.
        val rest = measurables.drop(1)
        fun leads(m: Measurable) = m.layoutId == ComposerBarLayout.LEADING || m.layoutId == ComposerBarLayout.FLEXIBLE ||
            m.layoutId == ComposerBarLayout.YIELDS
        val trailing = rest.filter { !leads(it) }.associateWith { it.measure(Constraints()) }
        var room = (width - trailing.values.sumOf { it.width + spacing }).coerceAtLeast(0)
        val flex = if (card) rest.firstOrNull { it.layoutId == ComposerBarLayout.FLEXIBLE } else null
        val leads = rest.filter { leads(it) }
        val tight = flex != null && leads.sumOf { it.maxIntrinsicWidth(Constraints.Infinity) + spacing } > room
        val leading = leads.filter { it !== flex }.associateWith { m ->
            val ideal = m.maxIntrinsicWidth(Constraints.Infinity)
            val max = if (tight && m.layoutId == ComposerBarLayout.YIELDS) (ideal - 1).coerceAtLeast(0) else room
            m.measure(Constraints(maxWidth = minOf(max, room))).also { room = (room - it.width - spacing).coerceAtLeast(0) }
        }.toMutableMap()
        if (flex != null) leading[flex] = flex.measure(Constraints(maxWidth = room))
        val buttons = rest.map { it to (trailing[it] ?: leading.getValue(it)) }
        val row = buttons
        val buttonsHeight = row.maxOfOrNull { it.second.height } ?: 0
        val taken = row.sumOf { it.second.width + spacing }
        // The field's width moves with the rest, from the pill's to the card's.
        val fieldWidth = lerp((width - taken).coerceAtLeast(0), width, t)
        val f = field.measure(Constraints.fixedWidth(fieldWidth))
        val pillHeight = maxOf(f.height, buttonsHeight)
        val cardHeight = f.height + (if (row.isEmpty()) 0 else rowGap + buttonsHeight)
        val height = lerp(pillHeight, cardHeight, t).coerceIn(constraints.minHeight, constraints.maxHeight)
        val lead = row.filter { leads(it.first) }.sumOf { it.second.width + spacing }
        layout(width, height) {
            val fieldY = lerp(pillHeight - f.height, 0, t)
            f.place(lerp(lead, 0, t), fieldY)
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
