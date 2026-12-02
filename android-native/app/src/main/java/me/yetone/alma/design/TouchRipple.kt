package me.yetone.alma.design

import android.graphics.RenderEffect
import android.graphics.RuntimeShader
import android.os.Build
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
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
import androidx.compose.ui.platform.LocalDensity
import kotlin.math.hypot

/**
 * The wake a finger leaves as it slides over the chat, as on iOS
 * (TouchRipple.swift): drops fall along its path, and the rings each one
 * sends out bend what they cross, as if the conversation lay under a thin
 * sheet of water. The finger is only watched (never consumed), so the
 * scroll is exactly as it was. Needs Android 13's RuntimeShader; before
 * that, and with Reduce Motion, none of it.
 */
@Stable
internal class TouchRipples {
    /** x, y (the list's own space, px), birth time (s), strength per drop, oldest first. */
    val drops = FloatArray(MAX_DROPS * 4)
    var count = 0
        private set
    /** Seconds on the clock the drops run on; the layer redraws as it moves. */
    var time by mutableFloatStateOf(0f)
    /** Bumped when a drop lands on a stopped clock, to start it again. */
    var wakes by mutableIntStateOf(0)
    private val epoch = System.nanoTime()
    var running = false

    fun now(): Float = (System.nanoTime() - epoch) / 1e9f

    fun drop(at: Offset, strength: Float) {
        val t = now()
        prune(t)
        if (count == MAX_DROPS) {
            System.arraycopy(drops, 4, drops, 0, (MAX_DROPS - 1) * 4)
            count--
        }
        val i = count * 4
        drops[i] = at.x; drops[i + 1] = at.y; drops[i + 2] = t; drops[i + 3] = strength
        count++
        time = t
        if (!running) { running = true; wakes++ }
    }

    /** Drops whose rings have run out leave; true while any are left. */
    fun prune(t: Float): Boolean {
        var dead = 0
        while (dead < count && t - drops[dead * 4 + 2] >= LIFE) dead++
        if (dead > 0) {
            System.arraycopy(drops, dead * 4, drops, 0, (count - dead) * 4)
            count -= dead
        }
        return count > 0
    }

    companion object {
        const val MAX_DROPS = 10
        const val LIFE = 1.5f
        /** The finger's travel between two drops (dp): closer and the rings merge into a smear. */
        const val SPACING_DP = 34f

        // Keep in step with TouchRipple.metal.
        internal const val SHADER = """
            uniform shader content;
            uniform float4 drops[10];
            uniform int count;
            uniform float time;
            uniform float density;
            const float LIFE = 1.5;
            half4 main(float2 position) {
                float speed = 190.0 * density;
                float wave = 0.27 / density;
                float amplitude = 2.4 * density;
                float2 shift = float2(0.0);
                float shade = 0.0;
                for (int i = 0; i < 10; i++) {
                    if (i >= count) break;
                    float4 d = drops[i];
                    float age = time - d.z;
                    if (age <= 0.0 || age >= LIFE) continue;
                    float2 away = position - d.xy;
                    float reach = length(away);
                    float x = reach - speed * age;
                    float width = (12.0 + 34.0 * age) * density;
                    float train = exp(-(x * x) / (2.0 * width * width));
                    float fade = exp(-1.5 * age) * (1.0 - smoothstep(LIFE * 0.6, LIFE, age));
                    float spread = inversesqrt(1.0 + reach / (140.0 * density));
                    float calm = smoothstep(0.0, 24.0 * density, reach);
                    float e = d.w * fade * spread * calm * train;
                    float phase = x * wave;
                    shift += (away / max(reach, 0.5)) * (amplitude * e * sin(phase));
                    shade += e * cos(phase);
                }
                float len = length(shift);
                float most = 5.0 * density;
                if (len > most) shift *= most / len;
                half4 color = content.eval(position + shift);
                color.rgb *= half(1.0 + 0.06 * clamp(shade, -1.0, 1.0));
                return color;
            }
        """
    }
}

/** The chat's list: a finger sliding over it leaves a wake through the rows. */
fun Modifier.touchRipple(): Modifier = composed {
    if (Build.VERSION.SDK_INT < 33 || LocalReduceMotion.current) return@composed this
    val density = LocalDensity.current.density
    val ripples = remember { TouchRipples() }
    val shader = remember { RuntimeShader(TouchRipples.SHADER) }
    LaunchedEffect(ripples.wakes) {
        while (ripples.running) {
            withFrameNanos { }
            val t = ripples.now()
            ripples.running = ripples.prune(t)
            ripples.time = t
        }
    }
    this
        .pointerInput(Unit) {
            val spacing = TouchRipples.SPACING_DP * density
            awaitEachGesture {
                // Watched on the way in and never consumed: the list's own
                // scroll sees every event as before.
                val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
                var last: Offset? = null
                var lastAt = down.uptimeMillis
                while (true) {
                    val event = awaitPointerEvent(PointerEventPass.Initial)
                    val change = event.changes.firstOrNull { it.id == down.id } ?: break
                    if (!change.pressed) break
                    val p = change.position
                    val from = last
                    if (from == null) {
                        // A tap leaves nothing; the wake starts once it slides.
                        if (hypot(p.x - down.position.x, p.y - down.position.y) < viewConfiguration.touchSlop) continue
                        ripples.drop(p, 0.55f)
                        last = p; lastAt = change.uptimeMillis
                    } else {
                        val gap = hypot(p.x - from.x, p.y - from.y)
                        if (gap < spacing) continue
                        val dt = (change.uptimeMillis - lastAt).coerceAtLeast(1L) / 1000f
                        // A slow, deliberate drag leaves soft rings; a quick
                        // swipe a livelier wake, never more than a full drop.
                        val speedDp = gap / density / dt
                        ripples.drop(p, (speedDp / 1600f).coerceIn(0.35f, 1f))
                        last = p; lastAt = change.uptimeMillis
                    }
                }
            }
        }
        .graphicsLayer {
            val t = ripples.time
            renderEffect = if (ripples.count > 0 && ripples.running) {
                shader.setFloatUniform("drops", ripples.drops)
                shader.setIntUniform("count", ripples.count)
                shader.setFloatUniform("time", t)
                shader.setFloatUniform("density", density)
                RenderEffect.createRuntimeShaderEffect(shader, "content").asComposeRenderEffect()
            } else {
                null
            }
        }
}
