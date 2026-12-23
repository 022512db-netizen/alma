package me.yetone.alma.design

import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.node.CompositionLocalConsumerModifierNode
import androidx.compose.ui.node.LayoutModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.currentValueOf
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.unit.Constraints
import kotlin.math.roundToInt

/**
 * How much of its long content a page sliding in lays out by now: a [share]
 * of 0 in the frame that composes the page, 1 once all of it is there (and
 * always, for a page that didn't slide in). [NavStack] steps it while the
 * page is still off screen or barely in, so that no one frame carries the
 * whole page.
 *
 * A chat's page was composed, its rows laid out and all of it drawn in the
 * one frame after the tap (postmortem/424).
 */
@Stable
class Arrival(private val read: () -> Float) {
    val share: Float get() = read()

    /** Past the first frame, the bars' alone. For what lists the rows: by
     *  [share] it would list them again at every step. */
    val begun: Boolean by derivedStateOf { read() > 0f }
}

val LocalArrival = staticCompositionLocalOf { Arrival { 1f } }

/** Where [share] of a page has arrived, and [nanos] more have passed: all of
 *  it in some 32 ms, four frames at 120 Hz and two at 60. A frame that came
 *  late brings no more than half with it. */
internal fun arrivedAfter(share: Float, nanos: Long): Float =
    (share + (nanos / 32_000_000f).coerceIn(0.1f, 0.5f)).coerceAtMost(1f)

/**
 * A list read from its end is laid out in as much of its height as has
 * arrived ([LocalArrival]), from the bottom up. Last among the modifiers, so
 * the ones before it see the list at its full size throughout.
 */
fun Modifier.arrivesFromEnd(): Modifier = this then ArrivesFromEndElement

private data object ArrivesFromEndElement : ModifierNodeElement<ArrivesFromEndNode>() {
    override fun create() = ArrivesFromEndNode()
    override fun update(node: ArrivesFromEndNode) {}
    override fun InspectorInfo.inspectableProperties() { name = "arrivesFromEnd" }
}

private class ArrivesFromEndNode : Modifier.Node(), LayoutModifierNode, CompositionLocalConsumerModifierNode {
    override fun MeasureScope.measure(measurable: Measurable, constraints: Constraints): MeasureResult {
        val full = constraints.maxHeight
        val height = if (constraints.hasBoundedHeight) arrivedHeight(currentValueOf(LocalArrival).share, full) else full
        val placeable = measurable.measure(
            if (height == full) constraints else constraints.copy(minHeight = height, maxHeight = height),
        )
        val shown = if (height == full) placeable.height else full
        return layout(placeable.width, shown) { placeable.place(0, shown - placeable.height) }
    }
}

/** The part of [full] laid out once [share] of the page has arrived. */
internal fun arrivedHeight(share: Float, full: Int): Int =
    if (share >= 1f) full else (full * share.coerceAtLeast(0f)).roundToInt()
