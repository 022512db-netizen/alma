package me.yetone.alma.design

import android.graphics.RenderEffect
import android.graphics.RuntimeShader
import android.os.Build
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.tween
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asComposeRenderEffect
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.platform.LocalDensity

import kotlin.math.min
import kotlin.math.pow

/**
 * The wave a sent message sends up through the chat, as on iOS
 * (SendRipple.swift): a ring leaves the top of the composer and every point
 * it passes swings out along its radius and settles, so the text under the
 * crest swells and shrinks like it is seen through water; a soft light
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
        const val DURATION = 0.8f
        const val AMPLITUDE_DP = 7f
        const val FREQUENCY = 90f
        const val DECAY = 10f
        const val SPEED_DP = 2000f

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
                color.rgb += half(0.12 * swing / amplitude) * color.a;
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
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current.density
    val dark = LocalDark.current
    val time = remember { Animatable(SendRipple.DURATION) }
    val at = remember { FloatArray(2) }
    val shader = remember { if (Build.VERSION.SDK_INT >= 33) RuntimeShader(SendRipple.SHADER) else null }
    LaunchedEffect(ripple.id) {
        if (ripple.id == 0) return@LaunchedEffect
        time.snapTo(0f)
        time.animateTo(SendRipple.DURATION, tween((SendRipple.DURATION * 1000).toInt(), easing = LinearEasing))
    }
    this
        .onGloballyPositioned { val p = it.positionInRoot(); at[0] = p.x; at[1] = p.y }
        // The light, over the rows (outside the wave's layer).
        .drawWithContent {
            drawContent()
            val t = time.value
            val o = ripple.origin
            if (t <= 0f || t >= 0.5f || o == Offset.Unspecified) return@drawWithContent
            val alpha = if (t < 0.08f) easeOut(t / 0.08f) else 1f - easeOut((t - 0.08f) / 0.42f)
            val radius = 110f * density * (0.5f + 0.85f * easeOut(min(1f, t / 0.5f)))
            val center = Offset(o.x - at[0], o.y - at[1])
            val peak = if (dark) 0.22f else 0.75f
            drawCircle(
                Brush.radialGradient(listOf(Color.White.copy(alpha = peak * alpha), Color.White.copy(alpha = 0f)), center, radius),
                radius, center,
            )
        }
        .graphicsLayer {
            val t = time.value
            val o = ripple.origin
            renderEffect = if (Build.VERSION.SDK_INT >= 33 && shader != null && !reduceMotion &&
                t > 0f && t < SendRipple.DURATION && o != Offset.Unspecified
            ) {
                shader.setFloatUniform("origin", o.x - at[0], o.y - at[1])
                shader.setFloatUniform("time", t)
                shader.setFloatUniform("amplitude", SendRipple.AMPLITUDE_DP * density)
                shader.setFloatUniform("frequency", SendRipple.FREQUENCY)
                shader.setFloatUniform("decay", SendRipple.DECAY)
                shader.setFloatUniform("speed", SendRipple.SPEED_DP * density)
                RenderEffect.createRuntimeShaderEffect(shader, "content").asComposeRenderEffect()
            } else {
                null
            }
        }
}

/** cubic-bezier(.23, 1, .32, 1), near enough: a strong ease-out. */
private fun easeOut(x: Float): Float = 1f - (1f - x.coerceIn(0f, 1f)).pow(4)
