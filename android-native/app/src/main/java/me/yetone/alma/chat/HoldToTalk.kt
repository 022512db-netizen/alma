package me.yetone.alma.chat

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import me.yetone.alma.artifacts.Dictation
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.Sys
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.monospaced
import me.yetone.alma.design.semibold
import me.yetone.alma.personal.personalGlass
import java.util.Locale

/**
 * Hold to talk in Alma's conversation (iOS: HoldToTalk.swift). The resting
 * field is the button, as in WeChat: a press held [HOLD_AFTER_MS] starts
 * listening and recording; sliding up [CANCEL_DISTANCE_DP] or onto the
 * card's Cancel and letting go drops it, onto Edit puts the words in the
 * field, anywhere else sends them as a voice message. A hold shorter than
 * [MINIMUM_HOLD_MS] was a slip and does nothing.
 */
object HoldToTalk {
    const val HOLD_AFTER_MS = 250L
    const val MINIMUM_HOLD_MS = 500L
    const val CANCEL_DISTANCE_DP = 60
    /** The focused field's long press: a little longer than a hold at
     *  rest, so a press to place the cursor is not taken for it. */
    const val FOCUSED_HOLD_AFTER_MS = 300L

    enum class Aim {
        /** Anywhere else: send. */
        None,
        /** Slid up past the cancel distance, not on a button: cancel. */
        SlideCancel,
        CancelButton,
        EditButton;

        val cancels: Boolean get() = this == SlideCancel || this == CancelButton
        val onButton: Boolean get() = this == CancelButton || this == EditButton
    }

    enum class Outcome { Tap, TooShort, Cancel, Edit, Send }

    /** What letting go at [aim] after [heldMs] does. */
    fun outcome(aim: Aim, heldMs: Long): Outcome = when {
        aim.cancels -> Outcome.Cancel
        aim == Aim.EditButton -> Outcome.Edit
        heldMs < MINIMUM_HOLD_MS -> Outcome.TooShort
        else -> Outcome.Send
    }

    /** Where the finger is: on a card button (with a little slop), past the cancel line, or neither. */
    fun aim(finger: Offset, dy: Float, cancelDistancePx: Float, cancelButton: Rect?, editButton: Rect?, slopPx: Float): Aim = when {
        cancelButton != null && cancelButton.inflate(slopPx).contains(finger) -> Aim.CancelButton
        editButton != null && editButton.inflate(slopPx).contains(finger) -> Aim.EditButton
        dy <= -cancelDistancePx -> Aim.SlideCancel
        else -> Aim.None
    }

    object Words {
        private val zh: Boolean get() = Locale.getDefault().language == "zh"
        val placeholder: String get() = if (zh) "按住 说话" else "Hold to talk"
        val release: String get() = if (zh) "松开 发送" else "Release to send"
        val releaseToCancel: String get() = if (zh) "松开 取消" else "Release to cancel"
        val releaseToEdit: String get() = if (zh) "松开 编辑" else "Release to edit"
        val cancel: String get() = if (zh) "取消" else "Cancel"
        val edit: String get() = if (zh) "编辑" else "Edit"
        val starting: String get() = if (zh) "正在准备…" else "Starting…"
        val listening: String get() = if (zh) "正在听…" else "Listening…"
        val sending: String get() = if (zh) "正在识别…" else "Finishing…"
    }
}

/**
 * The press that owns a hold: a tap (let go before [HoldToTalk.HOLD_AFTER_MS])
 * is [onTap]; a press that moves first is left to the list's scroll. Past
 * the delay [onBegin] starts the hold (false: it couldn't, e.g. no
 * microphone permission yet), then every move reports the finger in root
 * coordinates and how far it rose; letting go is [onRelease], and a
 * gesture taken away (the system's back swipe, the view leaving) is
 * [onInterrupted].
 */
fun Modifier.holdToTalkZone(
    onTap: () -> Unit,
    onBegin: () -> Boolean,
    onMove: (finger: Offset, dy: Float) -> Unit,
    onRelease: () -> Unit,
    onInterrupted: () -> Unit,
): Modifier = composed {
    val origin = remember { arrayOf(Offset.Zero) }
    val tap by rememberUpdatedState(onTap)
    val begin by rememberUpdatedState(onBegin)
    val move by rememberUpdatedState(onMove)
    val release by rememberUpdatedState(onRelease)
    val interrupted by rememberUpdatedState(onInterrupted)
    Modifier
        .onGloballyPositioned { origin[0] = it.positionInRoot() }
        .pointerInput(Unit) {
            awaitEachGesture {
                val down = awaitFirstDown(requireUnconsumed = false)
                // 1: let go (a tap); 2: moved or taken (a scroll); null: held.
                val early: Int? = withTimeoutOrNull(HoldToTalk.HOLD_AFTER_MS) {
                    var r = 0
                    while (r == 0) {
                        val c = awaitPointerEvent().changes.firstOrNull { it.id == down.id }
                        r = when {
                            c == null -> 2
                            !c.pressed -> 1
                            (c.position - down.position).getDistance() > viewConfiguration.touchSlop -> 2
                            else -> 0
                        }
                    }
                    r
                }
                when (early) {
                    1 -> { tap(); return@awaitEachGesture }
                    2 -> return@awaitEachGesture
                }
                if (!begin()) {
                    // Swallow the rest of this press.
                    while (awaitPointerEvent().changes.any { it.pressed }) {}
                    return@awaitEachGesture
                }
                down.consume()
                var ended = false
                try {
                    while (true) {
                        val e = awaitPointerEvent()
                        val c = e.changes.firstOrNull { it.id == down.id }
                        if (c == null || !c.pressed) {
                            c?.consume()
                            ended = true
                            release()
                            break
                        }
                        c.consume()
                        move(origin[0] + c.position, c.position.y - down.position.y)
                    }
                } finally {
                    if (!ended) interrupted()
                }
            }
        }
}

/**
 * The focused field's long press (iOS: FocusedFieldHold): with the
 * keyboard up, or words typed, a press held [HoldToTalk.FOCUSED_HOLD_AFTER_MS]
 * without moving starts the same hold. It watches on the Initial pass and
 * consumes nothing until then, so taps and drags stay the text's (cursor,
 * selection); once it starts it takes the press, which also keeps the
 * field's own long press (selection, Paste) from firing. [enabled] is read
 * at each press, so a hold this started survives the focus going away.
 */
fun Modifier.focusedFieldHold(
    enabled: () -> Boolean,
    onBegin: () -> Boolean,
    onMove: (finger: Offset, dy: Float) -> Unit,
    onRelease: () -> Unit,
    onInterrupted: () -> Unit,
): Modifier = composed {
    val origin = remember { arrayOf(Offset.Zero) }
    val on by rememberUpdatedState(enabled)
    val begin by rememberUpdatedState(onBegin)
    val move by rememberUpdatedState(onMove)
    val release by rememberUpdatedState(onRelease)
    val interrupted by rememberUpdatedState(onInterrupted)
    Modifier
        .onGloballyPositioned { origin[0] = it.positionInRoot() }
        .pointerInput(Unit) {
            val slop = 10.dp.toPx()
            awaitEachGesture {
                val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
                if (!on()) return@awaitEachGesture
                // true: held still long enough; false: let go, moved, or taken.
                val held = withTimeoutOrNull(HoldToTalk.FOCUSED_HOLD_AFTER_MS) {
                    var gone = false
                    while (!gone) {
                        val c = awaitPointerEvent(PointerEventPass.Initial).changes.firstOrNull { it.id == down.id }
                        gone = c == null || !c.pressed || (c.position - down.position).getDistance() > slop
                    }
                    false
                } ?: true
                if (!held || !begin()) return@awaitEachGesture
                var ended = false
                try {
                    while (true) {
                        val e = awaitPointerEvent(PointerEventPass.Initial)
                        val c = e.changes.firstOrNull { it.id == down.id }
                        if (c == null || !c.pressed) {
                            c?.consume()
                            ended = true
                            release()
                            break
                        }
                        c.consume()
                        move(origin[0] + c.position, c.position.y - down.position.y)
                    }
                } finally {
                    if (!ended) interrupted()
                }
            }
        }
}

/** Stands in the field while held: the voice's level as it comes, and the time. */
@Composable
fun HoldToTalkStrip(dictation: Dictation, startedAt: Long, cancelArmed: Boolean, modifier: Modifier = Modifier) {
    val levels = remember { mutableStateListOf<Float>() }
    var elapsed by remember { mutableLongStateOf(0L) }
    val level by rememberUpdatedState(dictation.level)
    LaunchedEffect(startedAt) {
        levels.clear()
        while (isActive) {
            elapsed = android.os.SystemClock.uptimeMillis() - startedAt
            levels.add(level.toFloat())
            if (levels.size > 64) levels.removeAt(0)
            delay(60)
        }
    }
    val tint = if (cancelArmed) Sys.red else Theme.Personal.ink
    Row(modifier, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        Box(Modifier.padding(start = 6.dp).size(8.dp).background(tint, CircleShape))
        T(VoiceNote.clock(elapsed), IosFont.subheadline.monospaced, tint)
        Canvas(Modifier.weight(1f).height(22.dp)) {
            val w = 2.5.dp.toPx()
            val gap = 2.dp.toPx()
            val minH = 3.dp.toPx()
            val count = ((size.width + gap) / (w + gap)).toInt().coerceAtLeast(1)
            // Newest at the right edge, older ones scrolling left.
            val shown = levels.takeLast(count)
            val start = size.width - shown.size * (w + gap) + gap
            for ((i, l) in shown.withIndex()) {
                val h = minH + (size.height - minH) * l.coerceIn(0f, 1f)
                drawRoundRect(
                    tint.copy(alpha = 0.85f),
                    topLeft = Offset(start + i * (w + gap), (size.height - h) / 2),
                    size = Size(w, h),
                    cornerRadius = CornerRadius(w / 2, w / 2),
                )
            }
        }
    }
}

/**
 * Above the held field: what letting go does, what was heard so far, and
 * Cancel and Edit to slide onto. Reports the buttons' places so the
 * holding finger can find them.
 */
@Composable
fun HoldToTalkCard(
    dictation: Dictation,
    aim: HoldToTalk.Aim,
    sending: Boolean,
    onButtons: (cancel: Rect, edit: Rect) -> Unit,
    modifier: Modifier = Modifier,
) {
    var cancelRect by remember { mutableStateOf<Rect?>(null) }
    var editRect by remember { mutableStateOf<Rect?>(null) }
    val failed = dictation.state as? Dictation.State.Failed
    val status = when {
        failed != null -> failed.message
        sending -> HoldToTalk.Words.sending
        aim.cancels -> HoldToTalk.Words.releaseToCancel
        aim == HoldToTalk.Aim.EditButton -> HoldToTalk.Words.releaseToEdit
        dictation.state == Dictation.State.Starting -> HoldToTalk.Words.starting
        dictation.transcript.isEmpty() -> HoldToTalk.Words.listening
        else -> HoldToTalk.Words.release
    }
    Column(
        modifier
            .fillMaxWidth()
            .personalGlass(RoundedCornerShape(22.dp))
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        T(status, IosFont.footnote.semibold, if (aim.cancels || failed != null) Sys.red else Theme.Personal.muted, maxLines = 2)
        if (dictation.transcript.isNotEmpty()) {
            T(dictation.transcript, IosFont.message, Theme.Personal.ink, maxLines = 4, overflow = TextOverflow.Ellipsis)
        }
        if (!sending) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                HoldButton(HoldToTalk.Words.cancel, aim == HoldToTalk.Aim.CancelButton, Sys.red, Modifier.weight(1f).onGloballyPositioned { c ->
                    cancelRect = c.boundsInRoot()
                    val e = editRect
                    if (e != null) onButtons(c.boundsInRoot(), e)
                })
                HoldButton(HoldToTalk.Words.edit, aim == HoldToTalk.Aim.EditButton, Theme.Personal.ink, Modifier.weight(1f).onGloballyPositioned { c ->
                    editRect = c.boundsInRoot()
                    val k = cancelRect
                    if (k != null) onButtons(k, c.boundsInRoot())
                })
            }
        }
    }
}

@Composable
private fun HoldButton(title: String, armed: Boolean, color: Color, modifier: Modifier) {
    val shape = RoundedCornerShape(14.dp)
    Box(
        modifier
            .height(44.dp)
            .background(if (armed) color else Color.Transparent, shape)
            .border(1.dp, if (armed) color else Theme.Personal.hairline, shape),
        contentAlignment = Alignment.Center,
    ) {
        val ink = when {
            !armed -> color
            color == Sys.red -> Color.White
            else -> Theme.Personal.onPrimary
        }
        T(title, IosFont.subheadline.semibold, ink)
    }
}

/** A word under the field after a hold that sent nothing (a failure). */
@Composable
fun HoldToTalkNote(text: String) {
    T(text, IosFont.footnote, Theme.Personal.muted, Modifier.fillMaxWidth().padding(horizontal = 24.dp), maxLines = 2)
}

/**
 * The field's text toolbar while a hold is on: [held] true, nothing shows
 * and what was showing goes away; otherwise it is the system's.
 */
class HoldAwareTextToolbar(
    private val system: androidx.compose.ui.platform.TextToolbar,
    private val held: () -> Boolean,
) : androidx.compose.ui.platform.TextToolbar {
    override val status get() = system.status

    override fun showMenu(
        rect: androidx.compose.ui.geometry.Rect,
        onCopyRequested: (() -> Unit)?,
        onPasteRequested: (() -> Unit)?,
        onCutRequested: (() -> Unit)?,
        onSelectAllRequested: (() -> Unit)?,
    ) {
        if (held()) { system.hide(); return }
        system.showMenu(rect, onCopyRequested, onPasteRequested, onCutRequested, onSelectAllRequested)
    }

    override fun showMenu(
        rect: androidx.compose.ui.geometry.Rect,
        onCopyRequested: (() -> Unit)?,
        onPasteRequested: (() -> Unit)?,
        onCutRequested: (() -> Unit)?,
        onSelectAllRequested: (() -> Unit)?,
        onAutofillRequested: (() -> Unit)?,
    ) {
        if (held()) { system.hide(); return }
        system.showMenu(rect, onCopyRequested, onPasteRequested, onCutRequested, onSelectAllRequested, onAutofillRequested)
    }

    override fun hide() = system.hide()
}
