package me.yetone.alma.chat

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.Spinner
import me.yetone.alma.design.T
import me.yetone.alma.design.monospaced
import me.yetone.alma.design.pressable

private const val BARS = 30
private val BAR_WIDTH = 2.5.dp
private val BAR_GAP = 2.dp
private val WAVE_HEIGHT = 24.dp

/**
 * A voice message as one row: a round play/pause button, the waveform
 * (bars left of the playhead in [tint], the rest dimmed), and the duration,
 * which counts the elapsed time while it plays. Tap or drag the waveform to
 * seek. [tint] is the ink of the bubble it sits in; the button's glyph is
 * [onTint].
 */
@Composable
fun VoiceCapsule(note: VoiceNote, tint: Color, onTint: Color, modifier: Modifier = Modifier) {
    val app = LocalApp.current
    val current = VoicePlayback.currentUrl == note.url
    val loading = current && VoicePlayback.loading
    val playing = current && VoicePlayback.playing
    val duration = if (current && VoicePlayback.durationMs > 0) VoicePlayback.durationMs else note.durationMs
    val position = if (current) VoicePlayback.positionMs else 0L
    val progress = if (current && duration > 0) (position.toFloat() / duration).coerceIn(0f, 1f) else 0f
    val bars = Waveform.resample(note.waveform, BARS)
    val noteState = rememberUpdatedState(note)
    val apiState = rememberUpdatedState(app?.api)

    Row(modifier, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        Box(
            Modifier
                .size(36.dp)
                .clip(CircleShape)
                .background(tint)
                .pressable(scale = 0.94f) { VoicePlayback.toggle(note, app?.api) }
                .semantics {
                    role = Role.Button
                    contentDescription = if (playing) "Pause voice message" else "Play voice message"
                },
            contentAlignment = Alignment.Center,
        ) {
            when {
                loading -> Spinner(16.dp, onTint)
                playing -> PauseGlyph(onTint)
                else -> PlayGlyph(onTint)
            }
        }
        Canvas(
            Modifier
                .width(BAR_WIDTH * BARS + BAR_GAP * (BARS - 1))
                .height(WAVE_HEIGHT)
                .pointerInput(Unit) {
                    detectTapGestures { o -> VoicePlayback.seek(noteState.value, apiState.value, o.x / size.width) }
                }
                .pointerInput(Unit) {
                    detectHorizontalDragGestures { change, _ ->
                        change.consume()
                        VoicePlayback.seek(noteState.value, apiState.value, change.position.x / size.width)
                    }
                },
        ) {
            val w = BAR_WIDTH.toPx()
            val gap = BAR_GAP.toPx()
            val minH = 3.dp.toPx()
            val dim = tint.copy(alpha = tint.alpha * 0.32f)
            for ((i, level) in bars.withIndex()) {
                val h = minH + (size.height - minH) * level
                val x = i * (w + gap)
                val lit = (i + 0.5f) / bars.size <= progress
                drawRoundRect(
                    if (lit) tint else dim,
                    topLeft = Offset(x, (size.height - h) / 2),
                    size = Size(w, h),
                    cornerRadius = CornerRadius(w / 2, w / 2),
                )
            }
        }
        T(
            VoiceNote.clock(if (current && (playing || position > 0)) position else duration),
            IosFont.footnote.monospaced,
            tint.copy(alpha = tint.alpha * 0.7f),
        )
    }
}

@Composable
private fun PlayGlyph(color: Color) {
    Canvas(Modifier.size(14.dp)) {
        val w = size.width
        val h = size.height
        // Nudged right so the triangle reads as centred in the circle.
        val p = Path().apply {
            moveTo(w * 0.22f, h * 0.08f)
            lineTo(w * 0.94f, h * 0.5f)
            lineTo(w * 0.22f, h * 0.92f)
            close()
        }
        drawPath(p, color)
    }
}

@Composable
private fun PauseGlyph(color: Color) {
    Canvas(Modifier.size(14.dp)) {
        val bw = size.width * 0.28f
        val r = CornerRadius(bw / 3, bw / 3)
        drawRoundRect(color, Offset(size.width * 0.14f, size.height * 0.08f), Size(bw, size.height * 0.84f), r)
        drawRoundRect(color, Offset(size.width * 0.58f, size.height * 0.08f), Size(bw, size.height * 0.84f), r)
    }
}
