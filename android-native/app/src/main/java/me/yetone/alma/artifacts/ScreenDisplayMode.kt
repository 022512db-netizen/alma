// Display scaling modes (Fit / Fill / 1:1), shortcut platform presets
// (Auto / macOS / Windows / Linux · Omarchy), and the bottom local text
// input bar for composing/editing CJK, pasted, or voice-dictated text
// before sending it to the remote computer. Mirrors ScreenDisplayMode.swift.

package me.yetone.alma.artifacts

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import kotlin.math.abs
import kotlin.math.min
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.Sym
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.pressable
import me.yetone.alma.design.semibold
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.L10n

// MARK: - Display scaling mode

/** How the remote desktop picture is scaled inside the stage's room. */
enum class ScreenScaleMode(
    val key: String,
    val title: String,
    val hint: String,
    val symbol: String?,
) {
    Fit(
        key = "fit",
        title = "Fit",
        hint = "Show the entire screen without cropping.",
        symbol = "aspectratio",
    ),
    Fill(
        key = "fill",
        title = "Fill",
        hint = "Fill the screen edge to edge; drag to pan cropped edges.",
        symbol = "arrow.up.left.and.arrow.down.right",
    ),
    Original(
        key = "original",
        title = "1:1",
        hint = "Show desktop pixels at native 1:1 scale; drag to pan.",
        symbol = null,
    );

    fun next(): ScreenScaleMode = when (this) {
        Fit -> Fill
        Fill -> Original
        Original -> Fit
    }

    /** Base picture size at `zoom.scale == 1f` inside [room] (dp). Always
     *  preserves [aspect] so both JPEG stills and WebRTC video fill the
     *  picture box edge to edge without distortion or inner bars. */
    fun contentSize(aspect: Float, room: Size, displaySize: Size): Size {
        if (room.width <= 0f || room.height <= 0f || aspect <= 0f || !aspect.isFinite()) return Size.Zero
        return when (this) {
            Fit -> screenStageFit(aspect, room)
            Fill -> {
                if (room.width / room.height > aspect) Size(room.width, room.width / aspect)
                else Size(room.height * aspect, room.height)
            }
            Original -> {
                if (displaySize.width <= 0f || displaySize.height <= 0f) {
                    screenStageFit(aspect, room)
                } else {
                    val displayAspect = displaySize.width / displaySize.height
                    if (abs(displayAspect - aspect) <= aspect * 0.02f) displaySize
                    else Size(displaySize.width, displaySize.width / aspect)
                }
            }
        }
    }

    companion object {
        const val PREF_KEY = "screen.scaleMode"

        fun fromKey(raw: String?): ScreenScaleMode =
            entries.firstOrNull { it.key == raw } ?: Fit

        /** Centered 1× zoom for [fit] inside [viewport]: zero for Fit (and
         *  for 1:1 smaller than the screen), centered negative offset when
         *  Fill or 1:1 overflows the viewport. */
        fun defaultZoom(fit: Size, viewport: Size): PageZoom {
            val ox = min(0f, (viewport.width - fit.width) / 2f)
            val oy = min(0f, (viewport.height - fit.height) / 2f)
            return PageZoom(1f, Offset(ox, oy))
        }
    }
}

// MARK: - Shortcut presets

/** The resolved shortcut layout used by [ScreenQuickRow] and [ScreenMoreKeys]. */
enum class ScreenShortcutPlatform(val title: String) {
    Mac("macOS"),
    Windows("Windows"),
    Linux("Linux · Omarchy"),
}

/** User-selectable shortcut preset (persisted in [Defaults]). */
enum class ScreenShortcutPreset(val key: String, val title: String, val shortTitle: String) {
    Auto("auto", "Auto", "Auto"),
    Mac("mac", "macOS", "macOS"),
    Windows("windows", "Windows", "Win"),
    Linux("linux", "Linux · Omarchy", "Linux");

    fun resolve(
        hostPlatform: String?,
        hostDesktop: String?,
        windowCloseKind: String?,
        hasWorkspaces: Boolean,
        typeToUnlock: Boolean,
    ): ScreenShortcutPlatform = when (this) {
        Mac -> ScreenShortcutPlatform.Mac
        Windows -> ScreenShortcutPlatform.Windows
        Linux -> ScreenShortcutPlatform.Linux
        Auto -> {
            when (hostPlatform?.lowercase()) {
                "linux" -> ScreenShortcutPlatform.Linux
                "windows", "win32" -> ScreenShortcutPlatform.Windows
                "darwin", "macos" -> ScreenShortcutPlatform.Mac
                else -> when {
                    !hostDesktop.isNullOrEmpty() -> ScreenShortcutPlatform.Linux
                    windowCloseKind == "windows" -> ScreenShortcutPlatform.Windows
                    hasWorkspaces || typeToUnlock -> ScreenShortcutPlatform.Linux
                    else -> ScreenShortcutPlatform.Mac
                }
            }
        }
    }

    companion object {
        const val PREF_KEY = "screen.shortcutPreset"

        fun fromKey(raw: String?): ScreenShortcutPreset =
            entries.firstOrNull { it.key == raw } ?: Auto
    }
}

// MARK: - Bottom local text input bar

/** Splits composed local text into wire actions ([Action.Text] per line and
 *  [Action.Enter] for line breaks / optional trailing Enter), ensuring reliable
 *  multi-line and CJK delivery across macOS, Windows, and Linux Wayland/X11. */
object ScreenLocalInput {
    const val ENTER_PREF_KEY = "screen.localInputSendEnter"

    sealed class Action {
        data class Text(val value: String) : Action()
        data object Enter : Action()
    }

    fun actions(raw: String, pressEnter: Boolean): List<Action> {
        if (raw.isEmpty()) return emptyList()
        val normalized = raw.replace("\r\n", "\n").replace("\r", "\n")
        val lines = normalized.split("\n")
        val out = ArrayList<Action>(lines.size * 2)
        for ((i, line) in lines.withIndex()) {
            if (i > 0) out.add(Action.Enter)
            if (line.isNotEmpty()) out.add(Action.Text(line))
        }
        if (pressEnter) out.add(Action.Enter)
        return out
    }
}

/** Local text composer sitting above [ScreenQuickRow]: lets users compose,
 *  edit, paste, or dictate Chinese/CJK/English text natively before sending
 *  it to the remote computer. */
@Composable
internal fun ScreenLocalInputBar(
    live: ScreenLiveModel,
    onClose: () -> Unit,
) {
    var sendWithEnter by remember { mutableStateOf(Defaults.bool(ScreenLocalInput.ENTER_PREF_KEY)) }
    val requester = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    val draft = live.localInputDraft
    val canSend = live.bound && draft.isNotEmpty()

    LaunchedEffect(Unit) {
        runCatching { requester.requestFocus() }
        keyboard?.show()
    }

    fun send() {
        val text = live.localInputDraft
        if (!live.bound || text.isEmpty()) return
        Haptics.impact(Haptics.Impact.Light)
        live.sendLocalText(text, pressEnter = sendWithEnter)
        live.localInputDraft = ""
    }

    Row(
        Modifier.fillMaxWidth()
            .quickGlass(RoundedCornerShape(20.dp), solid = true)
            .padding(horizontal = 8.dp, vertical = 6.dp)
            .testTag("screen.localInputBar"),
        verticalAlignment = Alignment.Bottom,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(
            Modifier.size(28.dp, 32.dp)
                .pressable(scale = 0.92f) {
                    Haptics.selection()
                    keyboard?.hide()
                    onClose()
                }
                .semanticsLabel("Close Local Input")
                .testTag("screen.localInput.close"),
            contentAlignment = Alignment.Center,
        ) {
            Sym("xmark", IosFont.caption.semibold, Theme.Text.secondary)
        }

        Box(
            Modifier.weight(1f).heightIn(min = 32.dp).padding(vertical = 6.dp),
            contentAlignment = Alignment.CenterStart,
        ) {
            if (draft.isEmpty()) {
                T("Type text to send…", IosFont.subheadline, Theme.Text.tertiary, maxLines = 1)
            }
            BasicTextField(
                value = draft,
                onValueChange = { live.localInputDraft = it },
                modifier = Modifier.fillMaxWidth().focusRequester(requester).testTag("screen.localInput.field"),
                textStyle = IosFont.subheadline.copy(color = Theme.Text.primary),
                cursorBrush = SolidColor(Theme.accent),
                maxLines = 4,
                keyboardOptions = KeyboardOptions(
                    capitalization = KeyboardCapitalization.None,
                    imeAction = ImeAction.Default,
                ),
            )
        }

        if (draft.isNotEmpty()) {
            Box(
                Modifier.size(24.dp, 32.dp)
                    .pressable(scale = 0.92f) {
                        Haptics.selection()
                        live.localInputDraft = ""
                    }
                    .semanticsLabel("Clear")
                    .testTag("screen.localInput.clear"),
                contentAlignment = Alignment.Center,
            ) {
                Sym("xmark.circle.fill", IosFont.subheadline, Theme.Text.tertiary)
            }
        }

        Box(
            Modifier.size(30.dp, 32.dp)
                .clip(CircleShape)
                .background(if (sendWithEnter) Theme.accent.copy(alpha = 0.22f) else Color.White.copy(alpha = 0.10f))
                .then(
                    if (sendWithEnter) Modifier.border(1.dp, Theme.accent.copy(alpha = 0.6f), CircleShape)
                    else Modifier,
                )
                .pressable(scale = 0.92f) {
                    Haptics.selection()
                    sendWithEnter = !sendWithEnter
                    Defaults.set(ScreenLocalInput.ENTER_PREF_KEY, sendWithEnter)
                }
                .semanticsLabel(if (sendWithEnter) L10n.tr("Send + Enter: On") else L10n.tr("Send + Enter: Off"))
                .testTag("screen.localInput.enterToggle"),
            contentAlignment = Alignment.Center,
        ) {
            Sym("return", IosFont.caption.semibold, if (sendWithEnter) Theme.accent else Theme.Text.secondary)
        }

        Box(
            Modifier.size(32.dp)
                .alpha(if (canSend) 1f else 0.38f)
                .clip(CircleShape)
                .background(Theme.accent)
                .pressable(enabled = canSend, scale = 0.92f) { send() }
                .semanticsLabel("Send")
                .testTag("screen.localInput.send"),
            contentAlignment = Alignment.Center,
        ) {
            Sym("paperplane.fill", IosFont.caption.semibold, Theme.Palette.primaryForeground)
        }
    }
}
