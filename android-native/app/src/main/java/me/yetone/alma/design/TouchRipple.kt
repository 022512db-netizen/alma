package me.yetone.alma.design

import android.graphics.Bitmap
import android.graphics.BitmapShader
import android.graphics.RenderEffect
import android.graphics.RuntimeShader
import android.graphics.Shader
import android.os.Build
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.asComposeRenderEffect
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import java.nio.ByteBuffer
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.exp
import kotlin.math.hypot
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow

/**
 * The wake a finger leaves as it slides over the chat, as on iOS
 * (TouchRipple.swift): the list lies under a thin sheet of water and the
 * finger drags through it. The water is a small wave simulation over the
 * list (a height per 6dp cell): where the finger passes it is pushed down,
 * and from there swells spread, run into each other into a wake behind the
 * finger, and settle. The rows under a swell bend with the surface, slowly
 * and as a whole, and the surface itself shades the page faintly. The
 * finger is only watched (never consumed), so the scroll is exactly as it
 * was. Needs Android 13's RuntimeShader; before that, and with Reduce
 * Motion, none of it.
 */
@Stable
internal class TouchRipples {
    private var cols = 0
    private var rows = 0
    private var height = FloatArray(0)
    private var before = FloatArray(0)
    private var after = FloatArray(0)
    private var pixels: ByteBuffer = ByteBuffer.allocate(0)
    var bitmap: Bitmap? = null
        private set
    var surface: BitmapShader? = null
        private set
    /** The last point the finger pressed (dp), while it is down. */
    private var finger: Offset? = null
    private var lastNanos = 0L
    private var lastPublishNanos = 0L
    private var owed = 0.0
    private var peak = 0f

    /** Bumped on every step the water takes; the layer redraws on it. */
    var frame by mutableIntStateOf(0)
    /** Bumped when the finger stirs still water, to start the clock again. */
    var wakes by mutableIntStateOf(0)
    var moving = false
        private set

    /** The list the water covers, in dp. */
    fun cover(widthDp: Float, heightDp: Float) {
        val c = ceil(widthDp / CELL).toInt() + 2
        val r = ceil(heightDp / CELL).toInt() + 2
        if ((c == cols && r == rows) || c <= 2 || r <= 2) return
        cols = c; rows = r
        height = FloatArray(c * r); before = FloatArray(c * r); after = FloatArray(c * r)
        val b = Bitmap.createBitmap(c, r, Bitmap.Config.ARGB_8888)
        bitmap = b
        pixels = ByteBuffer.allocate(b.rowBytes * r)
        surface = BitmapShader(b, Shader.TileMode.CLAMP, Shader.TileMode.CLAMP).apply {
            filterMode = BitmapShader.FILTER_MODE_LINEAR
        }
        calm()
    }

    fun down(at: Offset) { finger = at }

    fun slide(to: Offset) {
        finger?.let { press(it, to) }
        finger = to
        if (!moving && cols > 0) { moving = true; lastNanos = 0L; lastPublishNanos = 0L; owed = 0.0; wakes++ }
    }

    fun lift() { finger = null }

    /** Pushes the water down along the finger's path from [a] to [b] (dp). */
    private fun press(a: Offset, b: Offset) {
        if (cols == 0) return
        val length = hypot(b.x - a.x, b.y - a.y)
        if (length <= 0f) return
        val reach = ceil(3 * RADIUS / CELL).toInt()
        val n = max(1, ceil(length / 2).toInt())
        val depth = PUSH * length / n
        val spread = 1f / (2 * RADIUS * RADIUS)
        for (s in 1..n) {
            val f = s.toFloat() / n
            val cx = a.x + (b.x - a.x) * f
            val cy = a.y + (b.y - a.y) * f
            val gx = (cx / CELL).toInt()
            val gy = (cy / CELL).toInt()
            for (y in max(1, gy - reach)..min(rows - 2, gy + reach + 1)) {
                val dy = y * CELL - cy
                for (x in max(1, gx - reach)..min(cols - 2, gx + reach + 1)) {
                    val dx = x * CELL - cx
                    height[y * cols + x] -= depth * exp(-(dx * dx + dy * dy) * spread)
                }
            }
        }
    }

    /** One display frame: the steps owed since the last, then the picture. */
    fun tick(nanos: Long) {
        owed += if (lastNanos == 0L) STEP else min(0.05, (nanos - lastNanos) / 1e9)
        lastNanos = nanos
        var steps = 0
        while (owed >= STEP && steps < MAX_STEPS) { step(); owed -= STEP; steps++ }
        if (owed > STEP * MAX_STEPS) owed = STEP * MAX_STEPS
        if (finger == null && peak < 0.004f) {
            calm()
        } else if (steps > 0 || lastPublishNanos == 0L) {
            // Every frame the water moved: published at 30 Hz, the wake in
            // the text stepped under a page scrolling at the panel's 120.
            lastPublishNanos = nanos
            publish()
        }
    }

    /** One step of the wave equation, the border held still. */
    private fun step() {
        val c2 = (SPEED / RATE / CELL).pow(2)
        val keep = exp(-DAMPING / RATE).toFloat()
        val h = height; val p = before; val n = after
        var top = 0f
        for (y in 1 until rows - 1) {
            for (x in 1 until cols - 1) {
                val i = y * cols + x
                val here = h[i]
                val around = h[i - 1] + h[i + 1] + h[i - cols] + h[i + cols] - 4 * here
                val v = (here + (here - p[i]) * keep + c2 * around) * keep
                n[i] = v
                top = max(top, abs(v))
            }
        }
        peak = top
        before = h; height = n; after = p
    }

    /** Black with the height in its alpha (still water is half): no colour
     *  to manage, the alpha reaches the shader as it is. */
    private fun publish() {
        val b = bitmap ?: return
        val row = b.rowBytes
        val buf = pixels
        for (y in 0 until rows) {
            for (x in 0 until cols) {
                val v = (min(1f, max(0f, 0.5f + height[y * cols + x] * 0.5f)) * 255f + 0.5f).toInt()
                buf.put(y * row + x * 4 + 3, v.toByte())
            }
        }
        buf.rewind()
        b.copyPixelsFromBuffer(buf)
        buf.rewind()
        frame++
    }

    private fun calm() {
        height.fill(0f); before.fill(0f); after.fill(0f)
        peak = 0f
        lastPublishNanos = 0L
        moving = false
        frame++
    }

    companion object {
        // Keep in step with TouchRipple.swift and TouchRipple.metal.
        const val CELL = 6f          // dp per cell of water
        const val RATE = 120f        // steps a second
        const val STEP = 1.0 / 120
        /** Steps a frame may catch up (a 30 Hz frame owes four). */
        private const val MAX_STEPS = 4
        const val SPEED = 130f       // dp/s a swell runs
        const val DAMPING = 1.4f     // how fast the water calms, per second
        const val RADIUS = 12f       // dp, the finger's width in the water
        const val PUSH = 0.0045f     // how deep the finger pushes, per dp it slides

        internal const val SHADER = """
            uniform shader content;
            uniform shader heights;
            uniform float cell;
            uniform float density;
            float surface(float2 at) {
                return (heights.eval(at / cell + 0.5).a - 0.5) * 2.0;
            }
            half4 main(float2 position) {
                float2 dx = float2(cell, 0.0);
                float2 dy = float2(0.0, cell);
                float2 g = 0.5 * float2(surface(position + dx) - surface(position - dx),
                                        surface(position + dy) - surface(position - dy));
                // What lies a little down the slope shows through: a swell
                // bends a row as a whole, slowly, never letter by letter.
                float2 shift = -g * 1.8 * cell;
                float len = length(shift);
                float most = 3.0 * density;
                if (len > most) shift *= most / len;
                // Read at a pixel's centre, so still water leaves every row
                // exactly as crisp as it was.
                half4 color = content.eval(floor(position) + 0.5 + shift);
                // The water itself: a slope facing away from the light (top
                // left) darkens a touch, one facing it lightens.
                float light = clamp((g.x * 0.6 + g.y * 0.8) * 5.0, -1.0, 1.0);
                half a = half(0.07 * abs(light));
                half4 tint = light > 0.0 ? half4(0.0, 0.0, 0.0, 1.0) : half4(1.0, 1.0, 1.0, 1.0);
                return color * (1.0 - a) + tint * a;
            }
        """
    }
}

/** The chat's list: a finger sliding over it leaves a wake in the water over its rows. */
fun Modifier.touchRipple(): Modifier = composed {
    if (Build.VERSION.SDK_INT < 33 || stillWater) return@composed this
    val density = LocalDensity.current.density
    val ripples = remember { TouchRipples() }
    val shader = remember { RuntimeShader(TouchRipples.SHADER) }
    LaunchedEffect(ripples.wakes) {
        while (ripples.moving) withFrameNanos { ripples.tick(it) }
    }
    this
        .onSizeChanged { ripples.cover(it.width / density, it.height / density) }
        .pointerInput(Unit) {
            awaitEachGesture {
                // Watched on the way in and never consumed: the list's own
                // scroll sees every event as before.
                val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
                var sliding = false
                try {
                    while (true) {
                        val event = awaitPointerEvent(PointerEventPass.Initial)
                        val change = event.changes.firstOrNull { it.id == down.id } ?: break
                        val p = change.position
                        if (!sliding) {
                            // A tap leaves nothing; the wake starts once it slides.
                            if (hypot(p.x - down.position.x, p.y - down.position.y) < viewConfiguration.touchSlop) {
                                if (!change.pressed) break
                                continue
                            }
                            sliding = true
                            ripples.down(down.position / density)
                        }
                        ripples.slide(p / density)
                        if (!change.pressed) break
                    }
                } finally {
                    ripples.lift()
                }
            }
        }
        .graphicsLayer {
            ripples.frame
            val surface = ripples.surface
            renderEffect = if (ripples.moving && surface != null) {
                shader.setInputShader("heights", surface)
                shader.setFloatUniform("cell", TouchRipples.CELL * density)
                shader.setFloatUniform("density", density)
                RenderEffect.createRuntimeShaderEffect(shader, "content").asComposeRenderEffect()
            } else {
                null
            }
        }
}
