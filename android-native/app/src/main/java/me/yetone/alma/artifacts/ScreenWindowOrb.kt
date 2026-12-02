package me.yetone.alma.artifacts

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.design.Motion
import me.yetone.alma.design.Sym
import me.yetone.alma.design.T
import me.yetone.alma.design.floatingChrome
import me.yetone.alma.design.pressable
import me.yetone.alma.design.semibold
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.Haptics
import kotlin.math.roundToInt

/** The window orb's rules (as iOS's ScreenWindowOrb; the computer's own pick
 *  is electron/screen-previous-window.ts). */
object ScreenWindowOrb {
    const val WIDTH = 46f
    const val HEIGHT = 96f
    const val MARGIN = 8f

    /** The window in front: the one marked focused, or the list's first. */
    fun front(ws: List<ScreenWindowChoice>): ScreenWindowChoice? = ws.firstOrNull { it.focused } ?: ws.firstOrNull()

    /** The window the lower half goes back to: the first one (front to back)
     *  of another app, as ⌘Tab's. */
    fun previous(ws: List<ScreenWindowChoice>): ScreenWindowChoice? {
        val f = front(ws) ?: return null
        return ws.firstOrNull { it.id != f.id && appKey(it) != appKey(f) }
    }

    /** The list as it is once window `id` comes forward. */
    fun forward(ws: List<ScreenWindowChoice>, id: Long): List<ScreenWindowChoice> {
        val w = ws.firstOrNull { it.id == id } ?: return ws
        return listOf(w.copy(focused = true)) + ws.filter { it.id != id }.map { if (it.focused) it.copy(focused = false) else it }
    }

    /** Where a dropped orb settles (centre in the room, dp): the nearer side,
     *  at the height let go (0 top … 1 bottom). */
    fun settle(x: Float, y: Float, roomWidth: Float, roomHeight: Float): Pair<Boolean, Double> {
        val top = HEIGHT / 2 + MARGIN
        val span = maxOf(1f, roomHeight - 2 * top)
        return (x > roomWidth / 2) to ((y - top) / span).coerceIn(0f, 1f).toDouble()
    }

    /** The orb's centre in the room (dp), from where it was left. */
    fun place(trailing: Boolean, y: Double, roomWidth: Float, roomHeight: Float): Pair<Float, Float> {
        val half = WIDTH / 2 + MARGIN
        val top = HEIGHT / 2 + MARGIN
        return (if (trailing) roomWidth - half else half) to (top + maxOf(0f, roomHeight - 2 * top) * y.coerceIn(0.0, 1.0).toFloat())
    }

    private fun appKey(w: ScreenWindowChoice) = w.bundleId ?: w.app
}

/**
 * The window orb over the picture (after InfyniDock's remote-touch ball): the
 * upper half is the app in front and opens the wall of windows; the lower half
 * is the app used before it and goes back to it. Dragged, it settles on the
 * nearer side, where it stays next time; left alone, it fades back.
 */
@Composable
fun ScreenWindowOrbLayer(live: ScreenLiveModel, modifier: Modifier = Modifier) {
    BoxWithConstraints(modifier.fillMaxSize()) {
        val roomW = maxWidth.value
        val roomH = maxHeight.value
        val density = LocalDensity.current
        val reduce = LocalReduceMotion.current
        val scope = rememberCoroutineScope()
        var trailing by remember { mutableStateOf(if (Defaults.contains(KEY_SIDE)) Defaults.bool(KEY_SIDE) else true) }
        var yFraction by remember { mutableStateOf(Defaults.double(KEY_Y) ?: 0.42) }
        val dx = remember { Animatable(0f) }
        val dy = remember { Animatable(0f) }
        var dragging by remember { mutableStateOf(false) }
        var touched by remember { mutableIntStateOf(0) }
        var awake by remember { mutableStateOf(true) }
        LaunchedEffect(touched) {
            awake = true
            delay(3000)
            awake = false
        }
        // The two apps follow the computer while the orb is up.
        LaunchedEffect(live) {
            while (true) {
                live.requestOrbWindows()
                delay(2000)
            }
        }
        val alpha by animateFloatAsState(if (awake || dragging) 1f else 0.45f, tween(250, easing = Motion.enter), label = "orb-idle")
        val lift by animateFloatAsState(if (dragging && !reduce) 1.06f else 1f, tween(200, easing = Motion.enter), label = "orb-lift")
        val (cx, cy) = ScreenWindowOrb.place(trailing, yFraction, roomW, roomH)
        val ws = live.windowChoices
        val front = ScreenWindowOrb.front(ws)
        val prev = ScreenWindowOrb.previous(ws)
        Column(
            Modifier
                .offset {
                    IntOffset(
                        (with(density) { (cx - ScreenWindowOrb.WIDTH / 2).dp.toPx() } + dx.value).roundToInt(),
                        (with(density) { (cy - ScreenWindowOrb.HEIGHT / 2).dp.toPx() } + dy.value).roundToInt(),
                    )
                }
                .size(ScreenWindowOrb.WIDTH.dp, ScreenWindowOrb.HEIGHT.dp)
                .graphicsLayer { this.alpha = alpha; scaleX = lift; scaleY = lift }
                .floatingChrome(CircleShape, tint = Color(0xFF131313))
                .testTag("screen.windowOrb")
                .pointerInput(roomW, roomH) {
                    detectDragGestures(
                        onDragStart = { dragging = true; touched++ },
                        onDragEnd = {
                            val x = cx + dx.value / density.density
                            val y = cy + dy.value / density.density
                            val (side, f) = ScreenWindowOrb.settle(x, y, roomW, roomH)
                            val (nx, ny) = ScreenWindowOrb.place(side, f, roomW, roomH)
                            // Keep it where it is, then glide to its side.
                            scope.launch {
                                dx.snapTo((x - nx) * density.density)
                                dy.snapTo((y - ny) * density.density)
                                trailing = side
                                yFraction = f
                                Defaults.set(KEY_SIDE, side)
                                Defaults.set(KEY_Y, f)
                                dragging = false
                                touched++
                                val spec = tween<Float>(if (reduce) 0 else 250, easing = Motion.enter)
                                launch { dx.animateTo(0f, spec) }
                                dy.animateTo(0f, spec)
                            }
                        },
                        onDragCancel = {
                            dragging = false
                            scope.launch { dx.snapTo(0f); dy.snapTo(0f) }
                        },
                    ) { change, amount ->
                        change.consume()
                        scope.launch {
                            dx.snapTo(dx.value + amount.x)
                            dy.snapTo(dy.value + amount.y)
                        }
                    }
                },
        ) {
            Box(
                Modifier.size(ScreenWindowOrb.WIDTH.dp, (ScreenWindowOrb.HEIGHT / 2).dp)
                    .testTag("screen.windowOrb.wall")
                    .semantics { contentDescription = "Windows" }
                    .pressable(scale = 0.94f, dim = 0.8f) {
                        Haptics.selection()
                        touched++
                        live.openWindowWall()
                    },
                contentAlignment = Alignment.Center,
            ) { OrbIcon(front?.icon, front?.app, 28.dp) }
            Box(Modifier.align(Alignment.CenterHorizontally).size(22.dp, 0.5.dp).background(Color.White.copy(alpha = 0.18f)))
            Box(
                Modifier.size(ScreenWindowOrb.WIDTH.dp, (ScreenWindowOrb.HEIGHT / 2).dp)
                    .testTag("screen.windowOrb.previous")
                    .semantics {
                        contentDescription = "Previous Window"
                        stateDescription = prev?.app ?: ""
                    }
                    .pressable(enabled = prev != null, scale = 0.94f, dim = 0.8f) {
                        Haptics.selection()
                        touched++
                        live.focusPrevious()
                    },
                contentAlignment = Alignment.Center,
            ) {
                Box {
                    OrbIcon(prev?.icon, prev?.app, 24.dp)
                    if (prev != null) {
                        Box(
                            Modifier.align(Alignment.BottomEnd).offset(5.dp, 4.dp).size(14.dp)
                                .background(Color.Black.copy(alpha = 0.55f), CircleShape),
                            contentAlignment = Alignment.Center,
                        ) { Sym("arrow.uturn.backward", 8.dp, Color.White) }
                    }
                }
            }
        }
    }
}

private const val KEY_SIDE = "screen.windowOrb.trailing"
private const val KEY_Y = "screen.windowOrb.y"

@Composable
private fun OrbIcon(icon: ImageBitmap?, app: String?, side: Dp) {
    when {
        icon != null -> Image(icon, null, Modifier.size(side).clip(RoundedCornerShape(side * 0.225f)))
        app != null -> Box(
            Modifier.size(side).background(Color.White.copy(alpha = 0.18f), RoundedCornerShape(side * 0.24f)),
            contentAlignment = Alignment.Center,
        ) { T(app.take(1), IosFont.footnote.semibold, Color.White) }
        else -> Box(Modifier.size(side), contentAlignment = Alignment.Center) {
            Sym("macwindow.on.rectangle", side * 0.6f, Color.White.copy(alpha = 0.85f))
        }
    }
}
