// Settings → Voice Input: which engine turns speech into words for the
// microphone in the agent chat and the screen pages (ScreenDictation.kt).
// Mirrors iOS VoiceInputSettings.swift; iOS's "Apple" engine is the phone's
// own recognizer here, "System".

package me.yetone.alma.settings

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import me.yetone.alma.artifacts.DoubaoKeys
import me.yetone.alma.artifacts.SenseVoiceModel
import me.yetone.alma.design.*
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.Haptics
import java.util.Locale

enum class DictationEngine(val raw: String) {
    System("system"),
    SenseVoice("senseVoice"),
    Doubao("doubao");

    val title: String
        get() = when (this) {
            System -> "System"
            SenseVoice -> "SenseVoice"
            Doubao -> "Doubao"
        }

    val subtitle: String
        get() = when (this) {
            System -> "Your phone's own recognizer, in its language. Nothing to set up."
            SenseVoice -> "On this device. Chinese, English, Japanese, Korean and Cantonese, mixed freely."
            Doubao -> "Volcengine's cloud recognizer, the one in the Doubao keyboard. Uses your own keys."
        }

    companion object {
        const val defaultsKey = "dictation.engine"

        // `@AppStorage`: the settings row and this page both redraw on a change.
        private var stored by mutableStateOf(Defaults.string(defaultsKey))

        var current: DictationEngine
            get() = entries.firstOrNull { it.raw == stored } ?: System
            set(value) {
                stored = value.raw
                Defaults.set(defaultsKey, value.raw)
            }
    }
}

@Composable
fun VoiceInputSettings() {
    val selected = DictationEngine.current
    val status = SenseVoiceModel.status
    var appID by remember { mutableStateOf(DoubaoKeys.appID()) }
    var accessToken by remember { mutableStateOf(DoubaoKeys.accessToken()) }
    var resourceID by remember {
        mutableStateOf(DoubaoKeys.resourceID().let { if (it == DoubaoKeys.defaultResource) "" else it })
    }
    var removing by remember { mutableStateOf(me.yetone.alma.support.DevFlags.env("ALMA_DEV_CONFIRM") == "remove") }
    val nav = LocalNav.current

    Box(Modifier.fillMaxSize().background(Theme.Surface.grouped)) {
        Column(
            Modifier.fillMaxSize().glassSource().verticalScroll(rememberScrollState())
                .padding(top = 11.dp + 54.dp + 8.dp).iosBottomSafeArea(),
        ) {
            // A header-less first section sits lower on iOS (measured 32pt).
            Spacer(Modifier.height(32.dp))
            IosSection {
                val engines = DictationEngine.entries
                engines.forEachIndexed { i, engine ->
                    IosRow(
                        onClick = {
                            Haptics.selection()
                            DictationEngine.current = engine
                            if (engine == DictationEngine.SenseVoice && status == SenseVoiceModel.Status.Missing) {
                                SenseVoiceModel.startDownload()
                            }
                        },
                        separator = i < engines.lastIndex,
                    ) {
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                            T(engine.title, IosFont.body, Theme.Text.primary)
                            T(engine.subtitle, IosFont.footnote, Theme.Text.secondary)
                        }
                        // HStack(spacing: 12) around Spacer(minLength: 8): 32pt before the check.
                        Spacer(Modifier.width(32.dp))
                        Sym("checkmark", IosFont.body.semibold, Theme.accent, Modifier.alpha(if (engine == selected) 1f else 0f))
                    }
                }
            }

            if (selected == DictationEngine.SenseVoice) {
                IosSection(
                    header = "SenseVoice Model",
                    footer = "SenseVoice-Small runs entirely on this device; your voice never leaves it.",
                ) {
                    when (status) {
                        SenseVoiceModel.Status.Missing ->
                            ButtonRow("Download (${byteCount(SenseVoiceModel.downloadSize)})", separator = false) {
                                SenseVoiceModel.startDownload()
                            }
                        is SenseVoiceModel.Status.Downloading -> {
                            IosRow {
                                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Row {
                                        T("Downloading…", IosFont.body, Theme.Text.primary, Modifier.weight(1f))
                                        T("${(status.fraction * 100).toInt()}%", IosFont.body, Theme.Text.secondary)
                                    }
                                    ProgressBar(status.fraction)
                                }
                            }
                            ButtonRow("Cancel", separator = false) { SenseVoiceModel.cancelDownload() }
                        }
                        SenseVoiceModel.Status.Ready -> {
                            IosRow {
                                T("Status", IosFont.body, Theme.Text.primary, Modifier.weight(1f), maxLines = 1)
                                T("Ready", IosFont.body, Theme.Text.secondary, maxLines = 1)
                            }
                            ButtonRow("Remove Model", color = Theme.Text.destructive, separator = false) { removing = true }
                        }
                        is SenseVoiceModel.Status.Failed -> {
                            IosRow { T(status.message, IosFont.footnote, Theme.Text.destructive, Modifier.weight(1f)) }
                            ButtonRow("Try Again", separator = false) { SenseVoiceModel.startDownload() }
                        }
                    }
                }
            }

            if (selected == DictationEngine.Doubao) {
                IosSection(
                    header = "Volcengine Keys",
                    footer = "From the Volcengine console → Doubao Speech → Streaming Speech Recognition (big model). " +
                        "Keys stay on this device, encrypted; audio goes to Volcengine while you dictate.",
                ) {
                    FieldRow(appID, "App ID") { appID = it; DoubaoKeys.setAppID(it) }
                    FieldRow(accessToken, "Access Token", secure = true) { accessToken = it; DoubaoKeys.setAccessToken(it) }
                    FieldRow(
                        resourceID, DoubaoKeys.defaultResource,
                        style = IosFont.callout.monospaced, separator = false,
                    ) { resourceID = it; DoubaoKeys.setResourceID(it) }
                }
            }
        }
        NavBar(
            title = { NavTitle("Voice Input") },
            modifier = Modifier.consumeWindowInsets(WindowInsets.statusBars),
            leading = { NavCircleButton("chevron.left", "Back") { nav?.pop() } },
        )
    }

    if (removing) {
        IosConfirmationDialog(
            title = "Remove the SenseVoice model?",
            message = "Frees about 240 MB. Voice input switches back to System until you download it again.",
            buttons = listOf(
                AlertButton("Cancel", AlertButton.Role.Cancel),
                AlertButton("Remove", AlertButton.Role.Destructive) {
                    SenseVoiceModel.remove()
                    DictationEngine.current = DictationEngine.System
                },
            ),
            onDismiss = { removing = false },
        )
    }
}

/** A `Button` row in a List: the title in the tint, leading. */
@Composable
private fun ButtonRow(title: String, color: androidx.compose.ui.graphics.Color = Theme.accent, separator: Boolean = true, onClick: () -> Unit) {
    IosRow(onClick = onClick, separator = separator) {
        T(title, IosFont.body, color, Modifier.weight(1f), maxLines = 1)
    }
}

/** A `TextField` row: the prompt in placeholder grey until typed over. */
@Composable
private fun FieldRow(
    value: String,
    prompt: String,
    secure: Boolean = false,
    style: TextStyle = IosFont.body,
    separator: Boolean = true,
    onChange: (String) -> Unit,
) {
    IosRow(separator = separator) {
        Box(Modifier.weight(1f)) {
            if (value.isEmpty()) T(prompt, style, Sys.tertiaryLabel, maxLines = 1)
            BasicTextField(
                value, onChange, Modifier.fillMaxWidth(),
                singleLine = true,
                textStyle = style.copy(color = Theme.Text.primary),
                cursorBrush = SolidColor(Theme.accent),
                visualTransformation = if (secure) PasswordVisualTransformation() else VisualTransformation.None,
                keyboardOptions = KeyboardOptions(
                    capitalization = KeyboardCapitalization.None,
                    autoCorrectEnabled = false,
                    keyboardType = if (secure) KeyboardType.Password else KeyboardType.Ascii,
                ),
            )
        }
    }
}

/** `ProgressView(value:)`: a 4pt capsule track, filled in the tint. */
@Composable
private fun ProgressBar(fraction: Double) {
    Box(Modifier.fillMaxWidth().height(4.dp).clip(RoundedCornerShape(2.dp)).background(Sys.gray5)) {
        Box(Modifier.fillMaxWidth(fraction.toFloat().coerceIn(0f, 1f)).fillMaxHeight().background(Theme.accent))
    }
}

/** `ByteCountFormatter(countStyle: .file)`: decimal megabytes, one place. */
private fun byteCount(bytes: Long): String = String.format(Locale.US, "%.1f MB", bytes / 1_000_000.0)
