// The floating-thumbnail chrome shared by the live pictures that shrink
// into a corner of the chat (the Mac's screen, the sidebar browser): a
// fixed-width card that drags to any corner, opens on a tap and closes
// for the turn with its × button. The picture inside is the caller's.
// Port of Chat/PIPFrame.swift.

package me.yetone.alma.chat

import me.yetone.alma.design.lift
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.VectorConverter
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalViewConfiguration
import androidx.compose.ui.platform.ViewConfiguration
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.launch
import me.yetone.alma.design.Motion
import me.yetone.alma.design.Sym
import me.yetone.alma.design.Theme
import me.yetone.alma.design.sysFont
import me.yetone.alma.support.Haptics

object PIPFrame {
    enum class Corner(val alignment: Alignment) {
        TopLeading(Alignment.TopStart),
        TopTrailing(Alignment.TopEnd),
        BottomLeading(Alignment.BottomStart),
        BottomTrailing(Alignment.BottomEnd),
    }

    val width = 160.dp
    internal val inset = 12.dp
}

/** Fills its parent; the card sits in one corner of it. */
@Composable
fun PIPFrame(
    label: String,
    closeLabel: String,
    onOpen: () -> Unit,
    onClose: () -> Unit,
    picture: @Composable () -> Unit,
) {
    var corner by remember { mutableStateOf(PIPFrame.Corner.BottomTrailing) }
    val drag = remember { Animatable(Offset.Zero, Offset.VectorConverter) }
    var area by remember { mutableStateOf(IntSize.Zero) }
    var cardSize by remember { mutableStateOf(IntSize.Zero) }
    val scope = rememberCoroutineScope()
    val shape = RoundedCornerShape(10.dp)

    // Top-left of the card (with its inset) when parked in a corner.
    fun base(c: PIPFrame.Corner): Offset {
        val right = c == PIPFrame.Corner.TopTrailing || c == PIPFrame.Corner.BottomTrailing
        val bottom = c == PIPFrame.Corner.BottomLeading || c == PIPFrame.Corner.BottomTrailing
        return Offset(
            if (right) (area.width - cardSize.width).toFloat() else 0f,
            if (bottom) (area.height - cardSize.height).toFloat() else 0f,
        )
    }

    // Let go: the thumbnail slides to the corner nearest where it was heading.
    fun settle(predicted: Offset, velocity: Offset = Offset.Zero) {
        val w = area.width.toFloat()
        val h = area.height.toFloat()
        val x = (if (corner == PIPFrame.Corner.TopTrailing || corner == PIPFrame.Corner.BottomTrailing) w else 0f) + predicted.x
        val y = (if (corner == PIPFrame.Corner.BottomLeading || corner == PIPFrame.Corner.BottomTrailing) h else 0f) + predicted.y
        val right = x > w / 2
        val bottom = y > h / 2
        val next = when {
            !right && !bottom -> PIPFrame.Corner.TopLeading
            right && !bottom -> PIPFrame.Corner.TopTrailing
            !right && bottom -> PIPFrame.Corner.BottomLeading
            else -> PIPFrame.Corner.BottomTrailing
        }
        if (next != corner) Haptics.selection()
        // The card moves to its new corner keeping its on-screen spot, then
        // the leftover offset springs to zero carrying the release velocity.
        val old = corner
        corner = next
        scope.launch {
            drag.snapTo(drag.value + base(old) - base(next))
            drag.animateTo(Offset.Zero, Motion.interactive(), initialVelocity = velocity)
        }
    }

    Box(Modifier.fillMaxSize().onSizeChanged { area = it }) {
        val baseVc = LocalViewConfiguration.current
        val slop = with(LocalDensity.current) { 4.dp.toPx() }
        val vc = remember(baseVc, slop) {
            object : ViewConfiguration by baseVc {
                override val touchSlop: Float get() = slop
            }
        }
        CompositionLocalProvider(LocalViewConfiguration provides vc) {
            Box(
                Modifier.align(corner.alignment)
                    .graphicsLayer {
                        translationX = drag.value.x
                        translationY = drag.value.y
                    }
                    .onSizeChanged { cardSize = it }
                    .padding(PIPFrame.inset)
                    .width(PIPFrame.width)
                    .pointerInput(Unit) {
                        val tracker = VelocityTracker()
                        detectDragGestures(
                            onDragStart = { tracker.resetTracking() },
                            onDragEnd = {
                                val v = tracker.calculateVelocity()
                                val vel = Offset(v.x, v.y)
                                // SwiftUI's predictedEndTranslation: where a flick would coast to.
                                settle(drag.value + vel * 0.25f, vel)
                            },
                            onDragCancel = { settle(drag.value) },
                        ) { change, amount ->
                            change.consume()
                            tracker.addPosition(change.uptimeMillis, change.position)
                            scope.launch(start = CoroutineStart.UNDISPATCHED) { drag.snapTo(drag.value + amount) }
                        }
                    }
                    .semantics { contentDescription = label },
            ) {
                Box(
                    Modifier.lift(10.dp, shape, edge = false, ambientColor = Color.Black.copy(alpha = 0.18f), spotColor = Color.Black.copy(alpha = 0.18f))
                        .clip(shape)
                        .border(1.dp, Theme.Surface.separator, shape)
                        .clickable(remember { MutableInteractionSource() }, null) {
                            Haptics.selection()
                            onOpen()
                        },
                ) { picture() }
                Box(
                    Modifier.offset((-6).dp, (-6).dp).size(20.dp).clip(CircleShape)
                        .background(Color.Black.copy(alpha = 0.55f))
                        .clickable(remember { MutableInteractionSource() }, null) {
                            Haptics.selection()
                            onClose()
                        }
                        .semantics { contentDescription = closeLabel },
                    contentAlignment = Alignment.Center,
                ) { Sym("xmark", sysFont(9, FontWeight.Bold), Color.White) }
            }
        }
    }
}
