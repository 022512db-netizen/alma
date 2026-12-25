package me.yetone.alma.design

import android.graphics.RenderEffect
import android.graphics.RuntimeShader
import android.os.Build
import androidx.annotation.RequiresApi
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.tween
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asComposeRenderEffect
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.platform.LocalDensity

import kotlin.math.pow

/**
 * The wave a sent message sends up through the chat, as on iOS
 * (SendRipple.swift): a ring leaves the top of the composer and every point
 * it passes swings out along its radius and settles, so the text under the
 * crest swells and shrinks like it is seen through water; in light mode a soft light
 * blooms where it left. The list stays live under it (a RenderEffect on its
 * layer). The wave needs Android 13's RuntimeShader; before that, and with
 * Reduce Motion, only the light.
 */
@Stable
class SendRipple {
    internal var id by mutableIntStateOf(0)
    /** The top centre of the composer, in root space, as it is now. */
    internal var composerTop = Offset.Unspecified
    /** Where the last wave left from. */
    internal var origin = Offset.Unspecified

    /** A message went: the wave leaves the composer as it is now. */
    fun fire() {
        origin = composerTop
        id += 1
    }

    companion object {
        // As on iOS, read off the reference recording: the front crosses a
        // phone in about half a second and every line it reaches rocks two
        // or three times (lifted up to ~1.3x, squeezed, tilted) before it
        // settles; the screen dims a touch and a wide light rises off the
        // composer meanwhile.
        const val DURATION = 1.4f
        const val AMPLITUDE_DP = 14f
        const val FREQUENCY = 34f
        const val DECAY = 5.5f
        const val SPEED_DP = 1800f

        internal const val SHADER = """
            uniform shader content;
            uniform float2 origin;
            uniform float time;
            uniform float amplitude;
            uniform float frequency;
            uniform float decay;
            uniform float speed;
            half4 main(float2 position) {
                float2 away = position - origin;
                float reach = length(away);
                float t = max(0.0, time - reach / speed);
                float swing = amplitude * sin(frequency * t) * exp(-decay * t);
                float2 along = reach > 0.5 ? away / reach : float2(0.0);
                half4 color = content.eval(position + swing * along);
                color.rgb *= half(1.0 + 0.12 * swing / amplitude);
                return color;
            }
        """
    }
}

/** Marks the composer: the wave leaves from its top centre. */
fun Modifier.sendRippleSource(ripple: SendRipple): Modifier = onGloballyPositioned {
    val b = it.boundsInRoot()
    ripple.composerTop = Offset(b.center.x, b.top)
}

/** The chat's list, which the wave runs through. */
fun Modifier.sendRipple(ripple: SendRipple): Modifier = composed {
    // Visual effects or Chat water off (or Remove animations): no send wave and no light.
    if (stillWater) return@composed this
    val density = LocalDensity.current.density
    val dark = LocalDark.current
    val time = remember { Animatable(SendRipple.DURATION) }
    val at = remember { FloatArray(2) }
    val wave = remember { if (Build.VERSION.SDK_INT >= 33) SendWave() else null }
    LaunchedEffect(ripple.id) {
        if (ripple.id == 0) return@LaunchedEffect
        time.snapTo(0f)
        time.animateTo(SendRipple.DURATION, tween((SendRipple.DURATION * 1000).toInt(), easing = LinearEasing))
    }
    this
        .onGloballyPositioned { val p = it.positionInRoot(); at[0] = p.x; at[1] = p.y }
        // The dim and the light, over the rows (outside the wave's layer).
        // Light mode only: dark is the wave alone (see SendRipple.swift) —
        // a quarter-black veil there was a dimmed panel the composer stood
        // out of, and white at a few percent a muddy grey dome the glass bent.
        .drawWithContent {
            drawContent()
            val t = time.value
            val o = ripple.origin
            if (dark || t <= 0f || t >= SendRipple.DURATION || o == Offset.Unspecified) return@drawWithContent
            val veil = when {
                t < 0.18f -> easeOut(t / 0.18f)
                t < 0.78f -> 1f
                else -> 1f - easeOut((t - 0.78f) / 0.6f)
            }
            drawRect(Color.Black.copy(alpha = veil * 0.09f))
            if (t >= 0.65f) return@drawWithContent
            val alpha = if (t < 0.1f) easeOut(t / 0.1f) else 1f - easeOut((t - 0.1f) / 0.55f)
            val grow = easeOut(t / 0.65f)
            val scale = 0.55f + 0.6f * grow
            val width = maxOf(size.width, 320f * density) * 1.3f * scale
            val height = 420f * density * scale
            val center = Offset(o.x - at[0], o.y - at[1] - 90f * density * grow)
            withTransform({ scale(width / height, 1f, center) }) {
                drawCircle(
                    Brush.radialGradient(
                        0f to Color.White.copy(alpha = 0.95f * alpha),
                        0.5f to Color.White.copy(alpha = 0.45f * alpha),
                        1f to Color.White.copy(alpha = 0f),
                        center = center, radius = height / 2,
                    ),
                    height / 2, center,
                )
            }
        }
        .graphicsLayer {
            val t = time.value
            val o = ripple.origin
            renderEffect = if (Build.VERSION.SDK_INT >= 33 && wave != null &&
                t > 0f && t < SendRipple.DURATION && o != Offset.Unspecified
            ) {
                wave.effect(o.x - at[0], o.y - at[1], t, density)
            } else {
                null
            }
        }
}

/**
 * The wave's shader, in a class of ours so that [sendRipple] never names
 * RuntimeShader: what `remember` hands back is cast to its type even when it
 * is null, and before Android 13 there is no such class to cast to. With Chat
 * water on, a chat died there as it opened (postmortem/489).
 */
@RequiresApi(33)
private class SendWave {
    private val shader = RuntimeShader(SendRipple.SHADER)

    fun effect(x: Float, y: Float, t: Float, density: Float): androidx.compose.ui.graphics.RenderEffect {
        shader.setFloatUniform("origin", x, y)
        shader.setFloatUniform("time", t)
        shader.setFloatUniform("amplitude", SendRipple.AMPLITUDE_DP * density)
        shader.setFloatUniform("frequency", SendRipple.FREQUENCY)
        shader.setFloatUniform("decay", SendRipple.DECAY)
        shader.setFloatUniform("speed", SendRipple.SPEED_DP * density)
        return RenderEffect.createRuntimeShaderEffect(shader, "content").asComposeRenderEffect()
    }
}

/** cubic-bezier(.23, 1, .32, 1), near enough: a strong ease-out. */
private fun easeOut(x: Float): Float = 1f - (1f - x.coerceIn(0f, 1f)).pow(4)
