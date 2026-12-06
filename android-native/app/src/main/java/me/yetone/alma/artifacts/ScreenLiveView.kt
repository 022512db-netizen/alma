// The Screen tab of the workspace sheet: the Mac's desktop, live, with
// the phone driving it. A thin status line on top, the picture in the
// middle (tap clicks, hold and lift right-clicks, drag scrolls, pinch zooms the
// view locally; in mouse mode it is a trackpad, see ScreenMouse), and a keyboard bar at the bottom: a row of keys the
// software keyboard lacks, then a field whose keys go straight to
// whatever has focus.

package me.yetone.alma.artifacts

import kotlinx.coroutines.launch
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.semantics.clearAndSetSemantics
import me.yetone.alma.design.iosBottomSafeArea
import me.yetone.alma.design.iosBottomInset
import android.content.ClipboardManager
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.Crossfade
import androidx.compose.foundation.layout.width
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.expandVertically
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import kotlinx.coroutines.delay
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isCtrlPressed
import androidx.compose.ui.input.key.isMetaPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.unit.Dp
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.platform.ClipboardManager as ComposeClipboard
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import me.yetone.alma.design.BorderedButton
import me.yetone.alma.design.IosMenu
import me.yetone.alma.design.IosSheet
import me.yetone.alma.design.MenuItem
import me.yetone.alma.design.NavBar
import me.yetone.alma.design.NavTextButton
import me.yetone.alma.design.NavTitle
import me.yetone.alma.design.Sys
import me.yetone.alma.design.ContentUnavailable
import me.yetone.alma.design.FullScreenCover
import me.yetone.alma.design.Hairline
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.Motion
import me.yetone.alma.design.Spinner
import me.yetone.alma.design.Sym
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.medium
import me.yetone.alma.design.pressable
import me.yetone.alma.design.semibold
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.JsonValue
import kotlin.math.min
import kotlin.math.roundToInt

@Composable
fun ScreenLiveView(live: ScreenLiveModel) {
    var zoom by remember { mutableStateOf(PageZoom()) }
    /** The same screen filling the phone, free to turn with it. */
    var fullScreen by remember { mutableStateOf(false) }
    /** Tap the status line: codec, frame rate and path instead of just the rate. */
    var linkDetail by remember { mutableStateOf(false) }
    /** The sheet choosing the whole screen or one window. */
    var picking by remember { mutableStateOf(false) }

    DisposableEffect(live) {
        live.retain()
        onDispose { live.release() }
    }
    LaunchedEffect(live) {
        if (DevFlags.dictationSample && !DevFlags.screenFull) {
            delay(2500)
            live.dictation.startSample()
        }
    }
    LaunchedEffect(live) {
        if (DevFlags.screenWindows.isNotEmpty() && !DevFlags.screenFull) {
            delay(1500)
            picking = true
        }
    }
    LaunchedEffect(live) {
        if (DevFlags.clipboardSample) {
            delay(3000)
            live.debugReceive(JsonValue.of("type" to "clipboard", "text" to "Copied on the Mac, now on the phone"))
        }
    }

    Column(Modifier.fillMaxSize()) {
        // MARK: Status
        ScreenStatusLine(
            live = live,
            linkDetail = linkDetail,
            onToggleDetail = { linkDetail = !linkDetail },
            zoomed = zoom.scale > 1,
            onResetZoom = { zoom = PageZoom() },
            onFullScreen = { fullScreen = true },
            onPickTarget = { picking = true },
        )
        Hairline(color = Theme.Surface.separator)
        Box(Modifier.weight(1f).fillMaxWidth().background(Theme.Surface.grouped)) {
            ScreenContent(live, zoom, tellsCanvas = !fullScreen, onZoom = { zoom = it })
        }
        if (live.bound) ScreenKeyboardBar(live)
    }

    FullScreenCover(visible = fullScreen, onDismiss = { fullScreen = false }, darkTop = true, darkBottom = false) {
        ScreenFullView(live) { fullScreen = false }
    }
    if (picking) ScreenTargetSheet(live) { picking = false }
}

/** A moment's word that takes the status line: the chosen window closed,
 *  or the computer's clipboard arrived. */
internal fun screenNotice(live: ScreenLiveModel): String? = when {
    live.windowClosedNotice -> "The window was closed"
    live.clipboardNotice -> "Copied from the computer"
    else -> null
}

/** What the status line says: the link, its trouble, or a notice. */
internal fun screenStatusText(live: ScreenLiveModel, linkDetail: Boolean, notice: String?): String {
    if (!live.connected) return live.lastError ?: "Connecting…"
    if (!live.bound) return live.lastError ?: "No display"
    if (live.unlockAtComputer) return if (live.typeToUnlock) "Locked — type the password to unlock" else "Locked — unlock it at the computer"
    if (notice != null) return notice
    return live.pictureStatus(linkDetail)
}

@Composable
private fun ScreenStatusLine(
    live: ScreenLiveModel,
    linkDetail: Boolean,
    onToggleDetail: () -> Unit,
    zoomed: Boolean,
    onResetZoom: () -> Unit,
    onFullScreen: () -> Unit,
    onPickTarget: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().height(36.dp).background(Theme.Surface.background)
            .padding(horizontal = Theme.Spacing.gutter),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(Modifier.size(6.dp).clip(CircleShape).background(if (live.bound) Theme.accent else Theme.Text.tertiary))
        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
            ScreenStatusText(live, linkDetail, onToggleDetail, primaryOnNotice = true)
        }
        // A desktop that can show one window gets the full picker; an older
        // one only its monitors, when it has several.
        if (live.windowsSupported) ScreenTargetPill(live, onClick = onPickTarget)
        else if (live.displays.size > 1) ScreenDisplayMenu(live)
        if (live.bound && live.workspaces.size > 1) ScreenWorkspaceMenu(live)
        if (live.rtcActive) ScreenQualityMenu(live)
        if (live.hasPicture) ScreenPointerModeButton(live)
        if (live.audioTrack != null) ScreenSoundButton(live)
        if (live.bound && !live.locked && !live.unlockAtComputer) ScreenLockButton(live)
        if (zoomed) {
            Box(
                Modifier.clickable(remember { MutableInteractionSource() }, null) {
                    Haptics.selection()
                    onResetZoom()
                },
            ) { T("1×", IosFont.footnote.medium, Theme.Text.primary) }
        }
        if (live.hasPicture) {
            Box(
                Modifier.size(28.dp)
                    .clickable(remember { MutableInteractionSource() }, null) {
                        Haptics.selection()
                        onFullScreen()
                    }
                    .semanticsLabel("Full screen"),
                contentAlignment = Alignment.Center,
            ) { Sym("arrow.up.left.and.arrow.down.right", IosFont.footnote.medium, Theme.Text.primary) }
        }
    }
}

/** The status words, cross-fading when the clipboard notice comes and goes;
 *  a tap shows the link's detail. */
@Composable
internal fun ScreenStatusText(live: ScreenLiveModel, linkDetail: Boolean, onToggleDetail: () -> Unit, primaryOnNotice: Boolean) {
    Crossfade(targetState = screenNotice(live), animationSpec = Motion.snappy(), label = "status") { notice ->
        T(
            screenStatusText(live, linkDetail, notice),
            IosFont.footnote,
            if (notice != null && primaryOnNotice) Theme.Text.primary else Theme.Text.secondary,
            modifier = Modifier.clickable(remember { MutableInteractionSource() }, null, enabled = live.link != null) {
                Haptics.selection()
                onToggleDetail()
            },
            maxLines = 1,
        )
    }
}

/** The picture, or why there is none. */
@Composable
internal fun ScreenContent(live: ScreenLiveModel, zoom: PageZoom, tellsCanvas: Boolean = true, restHeight: Float? = null, onZoom: (PageZoom) -> Unit) {
    Box(Modifier.fillMaxSize()) {
        ScreenPicture(live, zoom, tellsCanvas, restHeight, onZoom)
        if (live.hasPicture) ScreenMouseHint(Modifier.align(Alignment.TopCenter))
        if (live.hasPicture) ScreenFrozenBadge(live.frozen != null && !live.unlockAtComputer, Modifier.align(Alignment.TopCenter).padding(top = 10.dp))
        ScreenUnlockOverlay(live, Modifier.align(Alignment.BottomCenter))
        ScreenUnlockAtComputerOverlay(live, Modifier.align(Alignment.BottomCenter))
    }
}

/** Says the picture stopped while the computer is still sending, so a frozen
 *  picture never passes for a still screen (ScreenFreezeWatch). It goes away
 *  once the picture moves again; one that lasts is rebuilt by the model. */
@Composable
private fun ScreenFrozenBadge(frozen: Boolean, modifier: Modifier = Modifier) {
    val out = androidx.compose.animation.core.CubicBezierEasing(0.23f, 1f, 0.32f, 1f)
    AnimatedVisibility(
        visible = frozen,
        modifier = modifier,
        enter = fadeIn(androidx.compose.animation.core.tween(200, easing = out)) +
            scaleIn(androidx.compose.animation.core.tween(200, easing = out), initialScale = 0.94f),
        exit = fadeOut(androidx.compose.animation.core.tween(150, easing = out)),
    ) {
        Row(
            Modifier.background(Color.Black.copy(alpha = 0.62f), RoundedCornerShape(50)).padding(horizontal = 10.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Spinner(size = 12.dp, color = Color.White)
            T("Picture stalled", IosFont.caption.copy(fontWeight = FontWeight.Medium), Color.White)
        }
    }
}

@Composable
private fun ScreenPicture(live: ScreenLiveModel, zoom: PageZoom, tellsCanvas: Boolean, restHeight: Float?, onZoom: (PageZoom) -> Unit) {
    val err = live.lastError
    when {
        !live.connected && err != null && live.frame == null -> Box(Modifier.fillMaxSize().iosBottomSafeArea(), contentAlignment = Alignment.Center) {
            ContentUnavailable("Couldn't reach the computer", "wifi.exclamationmark", err) {
                BorderedButton("Try Again") { live.reconnect() }
            }
        }
        // Windows' lock screen: say so and wait, no Try Again to spin on.
        live.connected && live.unlockAtComputer && !live.hasPicture -> Box(Modifier.fillMaxSize().iosBottomSafeArea(), contentAlignment = Alignment.Center) {
            ContentUnavailable("The computer is locked", "lock.fill", live.unlockHint)
        }
        live.connected && !live.bound && err != null -> Box(Modifier.fillMaxSize().iosBottomSafeArea(), contentAlignment = Alignment.Center) {
            ContentUnavailable("Screen unavailable", "display.trianglebadge.exclamationmark", err)
        }
        // Streaming began but no picture came: say why, not spin.
        live.connected && !live.hasPicture && err != null -> Box(Modifier.fillMaxSize().iosBottomSafeArea(), contentAlignment = Alignment.Center) {
            ContentUnavailable("No picture yet", "display.trianglebadge.exclamationmark", err) {
                BorderedButton("Try Again") { live.reconnect() }
            }
        }
        live.hasPicture -> {
            LaunchedEffect(Unit) {
                // seedZoom
                if (DevFlags.browserZoom > 1 && zoom.scale == 1f) {
                    onZoom(PageZoom(DevFlags.browserZoom.toFloat(), Offset.Zero))
                }
            }
            // A hardware keyboard drives the computer from anywhere on the
            // page, not only from the typing field.
            Box(Modifier.fillMaxSize().screenHardwareKeys(live)) { ScreenStage(live, zoom, onZoom, tellsCanvas = tellsCanvas, restHeight = restHeight) }
        }
        else -> Box(Modifier.fillMaxSize().iosBottomSafeArea(), contentAlignment = Alignment.Center) { Spinner() }
    }
}

// MARK: - Display picker

/** Which of the computer's monitors to show, when it has more than one:
 *  an inline picker, each monitor's name over its size. */
@Composable
fun ScreenDisplayMenu(live: ScreenLiveModel, side: Dp = 28.dp, modifier: Modifier = Modifier) {
    var open by remember { mutableStateOf(false) }
    val selected = live.displayId ?: live.displays.firstOrNull { it.primary }?.id ?: -1
    Box(modifier) {
        Box(
            Modifier.size(side)
                .clickable(remember { MutableInteractionSource() }, null) { open = true }
                .semanticsLabel("Display"),
            contentAlignment = Alignment.Center,
        ) { Sym("display.2", IosFont.footnote.medium, Theme.Text.primary) }
        IosMenu(
            open, { open = false },
            live.displays.map { d ->
                MenuItem(
                    d.name,
                    checked = d.id == selected,
                    subtitle = if (d.width > 0) "${d.width} × ${d.height}" else null,
                ) {
                    Haptics.selection()
                    live.choose(d.id)
                }
            },
            // iOS 26 grows the menu over its button.
            alignment = Alignment.TopEnd,
        )
    }
}

// MARK: - Workspaces

/** The shown monitor's workspaces (Hyprland, Sway), like the bar on that
 *  desk: the label is the one on screen, the menu switches to another. */
@Composable
fun ScreenWorkspaceMenu(live: ScreenLiveModel, side: Dp = 28.dp, floating: Boolean = false, modifier: Modifier = Modifier) {
    var open by remember { mutableStateOf(false) }
    val current = live.workspaces.firstOrNull { it.active }
    Box(modifier) {
        Box(
            Modifier.defaultMinSize(minWidth = side, minHeight = side)
                .clickable(remember { MutableInteractionSource() }, null) { open = true }
                .semanticsLabel("Workspace"),
            contentAlignment = Alignment.Center,
        ) {
            val label = Modifier.padding(horizontal = if (floating) 10.dp else 4.dp)
            Box(
                if (floating) label
                else label.border(1.dp, Theme.Text.secondary.copy(alpha = 0.5f), RoundedCornerShape(6.dp)).padding(horizontal = 4.dp, vertical = 1.dp),
            ) {
                T(current?.name ?: "–", IosFont.footnote.semibold, Theme.Text.primary, maxLines = 1)
            }
        }
        IosMenu(
            open, { open = false },
            live.workspaces.map { w ->
                MenuItem(
                    w.name,
                    checked = w.active,
                    subtitle = w.apps.takeIf { it.isNotEmpty() }?.joinToString(", "),
                ) {
                    if (!w.active) {
                        Haptics.selection()
                        live.showWorkspace(w.id)
                    }
                }
            },
            alignment = Alignment.TopEnd,
        )
    }
}

// MARK: - Computer sheet

/** The computer's desktop in a sheet of its own: from the button beside
 *  Settings on the chats list, and from an agent pane's menu. */
@Composable
fun ComputerSheet(live: ScreenLiveModel, link: String? = null, done: () -> Unit) {
    val context = androidx.compose.ui.platform.LocalContext.current
    val host = link?.let { runCatching { android.net.Uri.parse(it).host }.getOrNull() }
    IosSheet(onDismiss = done, page = true) {
        Column(Modifier.fillMaxSize().background(Theme.Surface.background)) {
            NavBar(
                title = { NavTitle(host ?: "Computer") },
                leading = {
                    if (link != null) {
                        // Back to this phone for a link that needs nothing of the computer's.
                        me.yetone.alma.design.NavCircleButton("safari", contentDescription = "Open on This Device") {
                            runCatching { context.startActivity(android.content.Intent(android.content.Intent.ACTION_VIEW, android.net.Uri.parse(link))) }
                            done()
                        }
                    }
                },
                trailing = { NavTextButton("Done", weight = FontWeight.SemiBold) { done() } },
            )
            Box(Modifier.weight(1f)) {
                val tab = live.chromeTab
                if (tab != null) BrowserLiveView(live.remoteBrowser, "/ws/chrome?ack=1&tab=$tab", chrome = true)
                else ScreenLiveView(live)
                val opening = live.openingLink
                androidx.compose.animation.AnimatedVisibility(opening != null, enter = androidx.compose.animation.fadeIn(androidx.compose.animation.core.tween(200)), exit = androidx.compose.animation.fadeOut(androidx.compose.animation.core.tween(150))) {
                    val shown = remember { mutableStateOf(opening) }
                    if (opening != null) shown.value = opening
                    val site = shown.value?.let { runCatching { android.net.Uri.parse(it).host }.getOrNull() ?: it }.orEmpty()
                    Column(
                        Modifier.fillMaxSize().background(Theme.Surface.background).padding(20.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Spinner()
                        T("Opening $site on the computer…", IosFont.subheadline, Theme.Text.secondary)
                    }
                }
            }
        }
    }
}

// MARK: - Keyboard bar

private data class ScreenKey(val label: String, val symbol: String?, val key: String)

private val screenKeys = listOf(
    ScreenKey("esc", null, "Escape"),
    ScreenKey("tab", null, "Tab"),
    ScreenKey("", "arrow.up", "up"),
    ScreenKey("", "arrow.down", "down"),
    ScreenKey("", "arrow.left", "left"),
    ScreenKey("", "arrow.right", "right"),
    ScreenKey("⌘ C", null, "cmd+c"),
    ScreenKey("⌘ V", null, "cmd+v"),
    ScreenKey("⌘ Z", null, "cmd+z"),
    ScreenKey("⌘ tab", null, "cmd+tab"),
    ScreenKey("⌘ space", null, "cmd+space"),
)

/** A row of keys the software keyboard lacks, then the keyboard button: the
 *  phone's keyboard types straight into whatever has focus on the computer,
 *  with no box to type into first. It also comes up by itself when a click
 *  on the Mac lands in a text field, and goes away when the focus leaves.
 *  Shared by the Screen tab and the full-screen page. */
@Composable
fun ScreenKeyboardBar(live: ScreenLiveModel, onHide: (() -> Unit)? = null) {
    val dictating = live.dictation.state != Dictation.State.Idle
    var moreShown by rememberSaveable { mutableStateOf(false) }
    // This bar's claim on the keyboard: the frontmost bar holds it.
    val owner = remember { Any() }
    DisposableEffect(live, owner) {
        live.claimKeyboard(owner)
        onDispose { live.releaseKeyboard(owner) }
    }
    val front = live.keyboardOwners.lastOrNull() === owner
    val typing = live.keyboardShown && front
    // What the phone's input method is still composing (pinyin, kana):
    // shown in the button, since the field it lives in is not.
    var composing by remember { mutableStateOf("") }

    LaunchedEffect(live.dictation.isActive) {
        if (live.dictation.isActive) live.setKeyboard(false)
    }

    // `.safeAreaInset(edge: .bottom)`: the bar sits above the home indicator,
    // its background running down under it.
    Column(Modifier.fillMaxWidth().background(Theme.Surface.background).iosBottomSafeArea()) {
        Hairline(color = Theme.Surface.separator)
        AnimatedVisibility(
            visible = moreShown,
            enter = expandVertically(Motion.snappy()) + fadeIn(Motion.snappy()),
            exit = shrinkVertically(Motion.snappy()) + fadeOut(Motion.snappy()),
        ) {
            Column {
                ScreenMoreKeys(live)
                Hairline(color = Theme.Surface.separator)
            }
        }
        Row(
            Modifier.fillMaxWidth()
                .padding(start = Theme.Spacing.gutter, top = 8.dp, bottom = 2.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
        Row(
            Modifier.weight(1f).horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            ScreenPasteButton(live)
            for (m in ScreenModifier.entries) ScreenModifierKey(live, m)
            Box(Modifier.width(1.dp).height(20.dp).background(Theme.Surface.separator))
            for (k in screenKeys) {
                Box(
                    Modifier.screenKey(live, k.key)
                        .height(30.dp)
                        .clip(RoundedCornerShape(8.dp))
                        .background(Theme.Surface.composer)
                        // `.frame(minWidth: 34).padding(.horizontal, 8)`: the
                        // minimum is the label's, so a key is at least 50 wide.
                        .padding(horizontal = 8.dp)
                        .defaultMinSize(minWidth = 34.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    if (k.symbol != null) Sym(k.symbol, IosFont.footnote.medium, Theme.Text.primary)
                    else T(k.label, IosFont.footnote.medium, Theme.Text.primary, maxLines = 1)
                }
            }
            Spacer(Modifier.width(2.dp))
        }
        // Pinned outside the scroll: the way to F-keys and shortcuts.
        Box(
            Modifier.padding(start = 6.dp, end = Theme.Spacing.gutter)
                .pressable {
                    Haptics.selection()
                    moreShown = !moreShown
                }
                .height(30.dp)
                .clip(RoundedCornerShape(8.dp))
                .background(if (moreShown) Theme.accent.copy(alpha = 0.16f) else Theme.Surface.composer)
                .defaultMinSize(minWidth = 34.dp)
                .semantics { contentDescription = if (moreShown) "Fewer Keys" else "More Keys" },
            contentAlignment = Alignment.Center,
        ) {
            Sym(if (moreShown) "chevron.down" else "ellipsis", IosFont.footnote.semibold, if (moreShown) Theme.accent else Theme.Text.primary)
        }
        }

        // While dictating, the words take the row the field had.
        Box(
            Modifier.fillMaxWidth().padding(horizontal = Theme.Spacing.gutter, vertical = 8.dp),
            contentAlignment = Alignment.Center,
        ) {
            val rowAlpha by animateFloatAsState(if (dictating) 0f else 1f, Motion.snappy(), label = "row")
            Row(
                Modifier.fillMaxWidth().alpha(rowAlpha)
                    .then(if (dictating) Modifier.blockTouches() else Modifier),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                ScreenKeyGlyph(live, "delete.left", "Backspace", "Delete")
                Box(Modifier.weight(1f).height(36.dp), contentAlignment = Alignment.Center) {
                    // The keyboard's way onto the computer, unseen: it only
                    // has to hold the keyboard up.
                    LiveTypingField(
                        onType = { live.type(it) },
                        onKey = { live.key(it) },
                        live = live,
                        onPaste = { live.pastePhoneClipboard() },
                        focused = typing,
                        onDismissed = { if (front && live.keyboardShown) live.setKeyboard(false) },
                        onComposing = { composing = it },
                        modifier = Modifier.size(1.dp).alpha(0.01f).clearAndSetSemantics {},
                    )
                    ScreenKeyboardButton(live, typing, composing)
                }
                ScreenMicButton(live)
                ScreenKeyGlyph(live, "return", "Enter", "Return")
                if (onHide != null) {
                    // Full screen: the keys put away by their own bar, back
                    // to the corner keyboard button (as on iOS).
                    Box(
                        Modifier.size(36.dp)
                            .clickable(remember { androidx.compose.foundation.interaction.MutableInteractionSource() }, null) {
                                Haptics.selection()
                                onHide()
                            }
                            .semanticsLabel("Hide keys")
                            .testTag("screen.keysHide"),
                        contentAlignment = Alignment.Center,
                    ) { Sym("chevron.down", IosFont.body.medium, Theme.Text.primary) }
                }
            }
            androidx.compose.animation.AnimatedVisibility(
                visible = dictating,
                enter = fadeIn(Motion.snappy()) + scaleIn(Motion.snappy(), initialScale = 0.96f),
                exit = fadeOut(Motion.snappy()) + scaleOut(Motion.snappy(), targetScale = 0.96f),
            ) {
                DictationPill(live.dictation, onSend = { live.type(it) })
            }
        }
    }
}

/** Opens and closes the phone's keyboard by hand. While an input method
 *  composes, it shows the word being composed. */
@Composable
private fun ScreenKeyboardButton(live: ScreenLiveModel, typing: Boolean, composing: String) {
    val label = when {
        typing -> if (live.focusSecure) "Typing a password" else "Typing on the computer"
        else -> "Keyboard"
    }
    Row(
        Modifier.fillMaxSize()
            .clip(CircleShape)
            .pressable {
                Haptics.selection()
                live.toggleKeyboard()
            }
            .background(Theme.Surface.composer)
            .padding(horizontal = 12.dp)
            .semantics { contentDescription = if (typing) "Hide Keyboard" else "Show Keyboard" },
        horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (typing && composing.isNotEmpty()) {
            T(composing, IosFont.subheadline, Theme.Text.primary, maxLines = 1)
        } else {
            val color = if (typing) Theme.Text.secondary else Theme.Text.primary
            Sym(if (typing) "keyboard.chevron.compact.down" else if (live.focusSecure) "lock" else "keyboard", IosFont.subheadline, color)
            T(label, IosFont.subheadline, color, maxLines = 1)
        }
    }
}

/** An invisible zero-width space the field always holds before the caret.
 *  An empty field reads to the keyboard as the start of a sentence, and
 *  keyboards (whatever the field asks for) answer with Shift on: letters
 *  typed after a clear-out came out capitalised on the Mac. With something
 *  before the caret the keyboard stays lowercase, and Delete always has
 *  something to delete, so every keyboard sends it. */
private const val TYPING_SENTINEL = "\u200B"
private fun freshTyping() = TextFieldValue(TYPING_SENTINEL, TextRange(TYPING_SENTINEL.length))

/** How long the field keeps what was typed after the last keystroke before
 *  it goes back to the placeholder. */
private const val TYPING_IDLE_MS = 1_500L

/** What turns the text already typed on the computer into the field's text
 *  now, at the end of the line: Backspaces back to where they part, then
 *  the rest. Counted in characters as seen (an emoji is one Backspace). */
object TypingDiff {
    data class Edit(val erase: Int, val type: String)

    fun of(old: String, new: String): Edit {
        if (old == new) return Edit(0, "")
        val o = graphemes(old)
        val n = graphemes(new)
        val same = o.zip(n).takeWhile { it.first == it.second }.size
        return Edit(o.size - same, n.drop(same).joinToString(""))
    }

    private fun graphemes(s: String): List<String> {
        if (s.isEmpty()) return emptyList()
        val it = java.text.BreakIterator.getCharacterInstance()
        it.setText(s)
        val out = ArrayList<String>()
        var start = it.first()
        var end = it.next()
        while (end != java.text.BreakIterator.DONE) {
            out.add(s.substring(start, end))
            start = end
            end = it.next()
        }
        return out
    }
}

/**
 * The keyboard's way onto the computer: each character goes over as it is
 * typed, with nothing to send. Only text an input method is still composing
 * (pinyin, kana) stays here, so it is picked on the phone and goes over once
 * chosen. Delete is the computer's Backspace, and Return its Enter. A paste
 * (Ctrl/⌘V on a hardware keyboard) is the phone's clipboard pasted there,
 * whole, not typed out key by key. With `focused` given, the field takes
 * and lets go of the keyboard as told.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun LiveTypingField(
    onType: (String) -> Unit,
    onKey: (String) -> Unit,
    modifier: Modifier = Modifier,
    onPaste: (() -> Boolean)? = null,
    live: ScreenLiveModel? = null,
    focused: Boolean? = null,
    onDismissed: () -> Unit = {},
    onComposing: (String) -> Unit = {},
) {
    var value by remember { mutableStateOf(freshTyping()) }
    /** The field's text (after the placeholder) the computer has already. */
    var sent by remember { mutableStateOf("") }
    val style = IosFont.subheadline
    val requester = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    val focusManager = LocalFocusManager.current
    var hasFocus by remember { mutableStateOf(false) }

    /** Back to the placeholder, with nothing typed. Only between keystrokes
     *  (idle, Return, a hardware key): setting the field's text restarts the
     *  keyboard's connection, and what it sends meanwhile is dropped. */
    fun reset() {
        value = freshTyping()
        sent = ""
    }

    /** Whatever the field holds once nothing is being composed has been
     *  typed: what changed goes over, and the field keeps its text until
     *  typing pauses. Put back to the placeholder after every change, the
     *  field restarted the keyboard's connection on each keystroke, and
     *  keys typed quickly while it came back never reached the computer
     *  (Discord: tangcuyu). */
    fun flush(next: TextFieldValue) {
        val typed = next.text.replace(TYPING_SENTINEL, "")
        val composition = next.composition
        if (!next.text.startsWith(TYPING_SENTINEL)) {
            // The placeholder itself went: what changed, then a Backspace.
            TypingDiff.of(sent, typed).let { e ->
                repeat(e.erase) { onKey("Backspace") }
                if (e.type.isNotEmpty()) onType(e.type)
            }
            onKey("Backspace")
            onComposing("")
            reset()
            return
        }
        value = next
        if (composition != null) {
            val from = composition.min.coerceIn(0, next.text.length)
            val to = composition.max.coerceIn(from, next.text.length)
            onComposing(next.text.substring(from, to).replace(TYPING_SENTINEL, ""))
            return
        }
        onComposing("")
        val e = TypingDiff.of(sent, typed)
        repeat(e.erase) { onKey("Backspace") }
        if (e.type.isNotEmpty()) onType(e.type)
        sent = typed
    }

    // Typing paused: the field lets go of what it holds.
    LaunchedEffect(value) {
        if (value.composition != null || value.text == TYPING_SENTINEL) return@LaunchedEffect
        delay(TYPING_IDLE_MS)
        if (value.composition == null) reset()
    }

    if (focused != null) {
        LaunchedEffect(focused) {
            if (focused) {
                reset()
                runCatching { requester.requestFocus() }
                keyboard?.show()
            } else if (hasFocus) {
                keyboard?.hide()
                focusManager.clearFocus()
            }
        }
        // The keyboard put away with Back or its own button: closed by hand.
        val imeVisible = WindowInsets.isImeVisible
        var imeWasVisible by remember { mutableStateOf(false) }
        LaunchedEffect(imeVisible) {
            if (imeWasVisible && !imeVisible && focused) onDismissed()
            imeWasVisible = imeVisible
        }
    }

    // The selection menu's Paste reads the clipboard through this: hand it
    // to the computer's paste instead, and give the field nothing to insert
    // (`UITextField.paste(_:)` overridden on iOS).
    val system = LocalClipboardManager.current
    val clipboard = remember(system, onPaste) {
        if (onPaste == null) system else object : ComposeClipboard by system {
            override fun getText(): AnnotatedString? = if (onPaste()) null else system.getText()
        }
    }

    CompositionLocalProvider(LocalClipboardManager provides clipboard) {
    BasicTextField(
        value = value,
        onValueChange = { flush(it) },
        modifier = modifier.focusRequester(requester).onFocusChanged {
            val was = hasFocus
            hasFocus = it.isFocused
            // Letting go of the field hands a hardware keyboard back to
            // the screen, so it keeps driving the computer.
            if (!it.isFocused) {
                live?.let { m -> m.keysReclaim++ }
                if (was) onDismissed()
            }
        }.onPreviewKeyEvent { e ->
            // A physical key goes straight over (shortcuts, arrows, held
            // repeats), except while an input method is composing on the
            // phone, and except paste, which carries the phone's clipboard.
            val pasteChord = e.key == Key.V && (e.isCtrlPressed || e.isMetaPressed) && onPaste != null
            // What the field holds is on the computer already.
            val nothingTyped = value.text.replace(TYPING_SENTINEL, "").isEmpty()
            if (live != null && value.composition == null && !pasteChord && forwardHardwareKey(e, live)) {
                if (!nothingTyped) reset()
                return@onPreviewKeyEvent true
            }
            if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
            when {
                e.key == Key.Backspace && nothingTyped && value.composition == null -> { onKey("Backspace"); true }
                (e.key == Key.Enter || e.key == Key.NumPadEnter) && value.composition == null -> {
                    flush(value)
                    onKey("Enter")
                    reset()
                    true
                }
                e.key == Key.V && (e.isCtrlPressed || e.isMetaPressed) && onPaste != null -> onPaste()
                else -> false
            }
        },
        singleLine = true,
        textStyle = style.copy(color = Theme.Text.primary),
        cursorBrush = SolidColor(Theme.accent),
        keyboardOptions = KeyboardOptions(
            capitalization = KeyboardCapitalization.None,
            autoCorrectEnabled = false,
            imeAction = ImeAction.Default,
        ),
        keyboardActions = KeyboardActions(onAny = {
            flush(value)
            onKey("Enter")
            reset()
        }),
        decorationBox = { inner ->
            Box(Modifier.fillMaxHeight(), contentAlignment = Alignment.CenterStart) {
                inner()
            }
        },
    )
    }
}

/** `.allowsHitTesting(false)`: every touch on this subtree is swallowed
 *  before its children see it. */
private fun Modifier.blockTouches(): Modifier = this.pointerInput(Unit) {
    awaitPointerEventScope {
        while (true) {
            val e = awaitPointerEvent(PointerEventPass.Initial)
            e.changes.forEach { it.consume() }
        }
    }
}

// MARK: - Stage

/** The desktop picture at the display's aspect, zoomable, taking touches.
 *  With `interactive` off it is only a picture (the floating thumbnail). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ScreenStage(
    live: ScreenLiveModel,
    zoom: PageZoom,
    onZoom: (PageZoom) -> Unit,
    interactive: Boolean = true,
    modifier: Modifier = Modifier,
    /** Tells "Fit to phone screen" its room: off for the Screen tab's stage
     *  under the full page, which says the shape while it is up. */
    tellsCanvas: Boolean = true,
    /** The room's height with the keyboard down, in dp, when the page
     *  knows it: the shape "Fit to phone screen" asks for. The keys bar
     *  shown takes its row for good, the keyboard only for a while; the
     *  room the stage remembered couldn't tell them apart, and the Mac kept
     *  the bar-less shape under the bar. */
    restHeight: Float? = null,
) {
    // The old shape while the picture moves to a display of another
    // (ScreenLiveModel.shapeHold), then eased into the new one.
    // Outside a hold, the display's shape unless the picture drawn is
    // plainly another (ScreenPhoneFit.pictureAspect).
    val hold = live.shapeHold
    val drawn = live.drawnPixels.takeIf { it.width > 0 } ?: live.frame?.let { androidx.compose.ui.unit.IntSize(it.width, it.height) }
    val target = if (hold != null && hold.width > 0 && hold.height > 0) hold.width / hold.height
    else ScreenPhoneFit.pictureAspect(live.displaySize, drawn?.width ?: 0, drawn?.height ?: 0)
    val shape = remember { androidx.compose.animation.core.Animatable(target) }
    val morphs = live.shapeMorphs
    val seenMorphs = remember { intArrayOf(morphs) }
    LaunchedEffect(target, morphs) {
        if (morphs != seenMorphs[0]) {
            seenMorphs[0] = morphs
            // A morph on screen: strong ease-in-out, under 300ms.
            shape.animateTo(target, androidx.compose.animation.core.tween(260, easing = androidx.compose.animation.core.CubicBezierEasing(0.77f, 0f, 0.175f, 1f)))
        } else shape.snapTo(target)
    }
    // A change that isn't a morph shows at once (no frame behind); a morph
    // starts from the old shape, never a frame of the new one first.
    val aspect = if (shape.isRunning || morphs != seenMorphs[0]) shape.value else target

    if (interactive) {
        // The stage owns the whole room. At 1× the picture sits in the
        // middle of it, letterboxed to the Mac's shape; as it is zoomed the
        // box it shows through grows with it, up to the room, so a phone
        // held upright stops looking at a strip of a magnified desktop and
        // sees as much of it as the screen can hold.
        BoxWithConstraints(modifier.fillMaxSize().testTag("screen.room"), contentAlignment = Alignment.Center) {
            val room = Size(maxWidth.value, maxHeight.value)
            val fit = screenStageFit(aspect, room)
            // "Fit to phone screen" asks for a display at this shape: this
            // stage's steady room (the keyboard coming up doesn't reshape
            // the Mac's display), told while it is the one that says.
            val stageId = remember { Any() }
            val steady = remember { arrayOfNulls<Size>(1) }
            val canvas = ScreenPhoneFit.steady(if (restHeight != null) null else steady[0],
                if (restHeight != null) Size(room.width, maxOf(room.height, restHeight)) else room).also { steady[0] = it }
            LaunchedEffect(canvas, tellsCanvas) {
                if (tellsCanvas) live.notePhoneCanvas(canvas, stageId) else live.dropPhoneCanvas(stageId)
            }
            DisposableEffect(Unit) { onDispose { live.dropPhoneCanvas(stageId) } }
            // The software keyboard up: the Mac's display keeps its shape
            // whatever the room does (ScreenPhoneFit.keyboardUp).
            val imeUp = WindowInsets.isImeVisible
            LaunchedEffect(imeUp) { live.noteSoftKeyboard(imeUp) }
            val viewport = Size(min(room.width, fit.width * zoom.scale), min(room.height, fit.height * zoom.scale))

            // The room changed shape (the phone turned): a zoom measured in
            // the old one no longer lines up.
            var seenRoom by remember { mutableStateOf(room) }
            LaunchedEffect(room) {
                if (room != seenRoom) {
                    seenRoom = room
                    if (zoom.scale != 1f) onZoom(PageZoom())
                }
            }
            // How big the picture is shown, in device pixels: the Mac sends no more.
            val density = LocalDensity.current.density
            LaunchedEffect(fit, zoom.scale, density) {
                live.noteView(fit.width * zoom.scale * density, fit.height * zoom.scale * density)
            }
            // Out of sight, the Mac sends a few frames a second.
            val lifecycle = LocalLifecycleOwner.current.lifecycle
            DisposableEffect(lifecycle) {
                val o = LifecycleEventObserver { _, e ->
                    if (e == Lifecycle.Event.ON_STOP) live.noteBackground(true)
                    if (e == Lifecycle.Event.ON_START) live.noteBackground(false)
                }
                lifecycle.addObserver(o)
                onDispose { lifecycle.removeObserver(o) }
            }

            // Touch-mode taps still showing where they landed.
            val tapMarks = remember { androidx.compose.runtime.mutableStateListOf<ScreenTapMark>() }
            val markScope = androidx.compose.runtime.rememberCoroutineScope()
            val mark: (Offset, Boolean) -> Unit = { at, secondary ->
                val m = ScreenTapMark(at, secondary)
                tapMarks.add(m)
                markScope.launch {
                    kotlinx.coroutines.delay(ScreenTapMark.LIFE_MS + 50)
                    tapMarks.remove(m)
                }
            }

            // Top-leading, never centred: the layers are as big as the
            // magnified page, and centring them in the box would hide half
            // the overflow above the top with no way to drag it down.
            Box(
                Modifier.size(viewport.width.dp, viewport.height.dp).clipToBounds().background(Color.Black).testTag("screen.stage"),
            ) {
                Box(Modifier.placedLayer(fit.width * zoom.scale, fit.height * zoom.scale, zoom.offset)) {
                    ScreenLayers(live)
                }
                if (ScreenPointerMode.mouse && live.phoneDrawsPointer) {
                    // The phone as a trackpad: the pointer drawn where the
                    // Mac's is, in the box's own points.
                    ScreenCursor(screenCursorSpot(live.cursor, live.displaySize, fit, zoom), live.cursorShape)
                }
                if (tapMarks.isNotEmpty() && live.displaySize.width > 0) {
                    ScreenTapMarks(
                        tapMarks.toList(), fit.width / live.displaySize.width * zoom.scale, zoom.offset,
                        perPointDown = if (live.displaySize.height > 0) fit.height / live.displaySize.height * zoom.scale else null,
                    )
                }
            }
            // One touch view over the whole room, the box at `origin` in it,
            // so finger and picture agree and the black beside or below the
            // picture takes a pinch too. With one window shown, a tall one
            // or any held sideways, that black is most of the screen: a
            // pinch on it did nothing (Discord: Been).
            val origin = screenStageOrigin(viewport, room)
            // A trackpad in mouse mode even where the picture's own cursor
            // is the pointer (the phone then draws none), as on iOS.
            if (ScreenPointerMode.mouse) {
                ScreenTrackpad(
                    live = live,
                    size = fit,
                    viewport = viewport,
                    zoom = zoom,
                    onZoom = onZoom,
                    origin = origin,
                    modifier = Modifier.fillMaxSize(),
                )
                if (live.bound && fit.width > 0f && live.displaySize.width > 0f) {
                    // Along the room's right edge, where the thumb looks
                    // for it, beside the picture's box (as on iOS).
                    val top = maxOf(origin.y, 0f)
                    ScreenScrollStrip(
                        live, live.displaySize.width / fit.width / zoom.scale,
                        Modifier.align(Alignment.TopStart)
                            .offset(x = maxOf(0f, room.width - STRIP_WIDTH).dp, y = top.dp)
                            .height(maxOf(min(viewport.height, room.height - top), 0f).dp),
                    )
                }
            } else PageTouchSurface(
                size = fit,
                pageSize = live.displaySize,
                zoom = zoom,
                onZoom = onZoom,
                viewport = viewport,
                origin = origin,
                longPress = true,
                tapDrag = true,
                mouse = true,
                perAxis = true,
                anchorDrag = true,
                onEvent = { event ->
                    when (event) {
                        is PageTouchSurface.Event.Tap -> {
                            Haptics.impact(Haptics.Impact.Light)
                            mark(event.at, false)
                            live.click(event.at)
                        }
                        // The hold already buzzed as it armed.
                        is PageTouchSurface.Event.LongPress -> {
                            mark(event.at, true)
                            live.rightClick(event.at)
                        }
                        is PageTouchSurface.Event.Scroll -> live.scroll(event.at, event.by)
                        is PageTouchSurface.Event.SelectStart -> live.selectStart(event.at)
                        is PageTouchSurface.Event.SelectMove -> live.selectMove(event.at)
                        is PageTouchSurface.Event.SelectEnd -> live.selectEnd(event.at)
                        is PageTouchSurface.Event.MouseMove -> live.selectMove(event.at)
                        is PageTouchSurface.Event.MouseDown -> live.mouseDown(event.at)
                        is PageTouchSurface.Event.MouseUp -> live.selectEnd(event.at)
                        is PageTouchSurface.Event.MouseRight -> live.rightClick(event.at)
                    }
                },
                modifier = Modifier.fillMaxSize(),
            )
        }
    } else {
        Box(modifier.fillMaxWidth().aspectRatio(aspect).clipToBounds().background(Color.Black)) {
            ScreenLayers(live)
        }
    }
}

/** Where the box the picture shows through sits in the room (dp): in its
 *  middle, as the stage centres it. */
internal fun screenStageOrigin(viewport: Size, room: Size): Offset =
    Offset((room.width - viewport.width) / 2f, (room.height - viewport.height) / 2f)

/** Where Mac point `p` is drawn in the stage's box (dp): its fraction of
 *  the display across and down, each on its own, of the picture as laid
 *  out — the fraction a click there sends (PageTouchSurface's perAxis).
 *  One scale both ways (the width's) drew the pointer off the spot it
 *  clicked whenever the picture wasn't the display's shape. */
internal fun screenCursorSpot(p: Offset, display: Size, fit: Size, zoom: PageZoom): Offset {
    if (display.width <= 0 || display.height <= 0) return zoom.offset
    return Offset(p.x / display.width * fit.width * zoom.scale + zoom.offset.x, p.y / display.height * fit.height * zoom.scale + zoom.offset.y)
}

/** The picture at 1×: as wide as the room allows, or as tall (dp). */
internal fun screenStageFit(aspect: Float, room: Size): Size {
    if (room.width <= 0 || room.height <= 0) return Size.Zero
    if (room.width / room.height > aspect) return Size(room.height * aspect, room.height)
    return Size(room.width, room.width / aspect)
}

/** A child of an exact size (dp) at an offset (dp) from the parent's
 *  top-left corner, free of the parent's constraints. */
private fun Modifier.placedLayer(width: Float, height: Float, offset: Offset): Modifier = this.layout { measurable, constraints ->
    val p = measurable.measure(Constraints.fixed(maxOf(0, (width * density).roundToInt()), maxOf(0, (height * density).roundToInt())))
    layout(constraints.minWidth, constraints.minHeight) {
        p.place((offset.x * density).roundToInt(), (offset.y * density).roundToInt())
    }
}

@Composable
private fun ScreenLayers(live: ScreenLiveModel) {
    // The video this stage's own surface has drawn a frame of. A stage that
    // comes up on a link already playing (the conversation picked in the
    // sidebar, the picture-in-picture opened full) gets a new surface, which
    // draws nothing until the computer sends a frame, and a still screen
    // sends none: the last still stays under it until then, never black.
    var drewTrack by remember { mutableStateOf<org.webrtc.VideoTrack?>(null) }
    val track = live.videoTrack
    val drawn = live.rtcActive && track != null && track === drewTrack
    Box(Modifier.fillMaxSize()) {
        val frame = live.frame
        if (frame != null && !drawn) {
            Image(frame, null, Modifier.fillMaxSize(), contentScale = ContentScale.FillBounds)
        }
        track?.let { t ->
            RTCVideoSurface(t, { live.videoReady = true; drewTrack = t }, Modifier.fillMaxSize().alpha(if (drawn) 1f else 0f), onSize = live::noteDrawn)
        }
    }
}

// MARK: - Buttons

/** The phone's clipboard, pasted on the Mac. Sits first in the key row:
 *  the one key the Mac's keyboard cannot offer. Whether there is anything
 *  to paste is known without reading the clipboard (no system notice). */
@Composable
fun ScreenPasteButton(live: ScreenLiveModel) {
    var hasText by remember { mutableStateOf(Pasteboard.hasStrings) }
    DisposableEffect(Unit) {
        val l = ClipboardManager.OnPrimaryClipChangedListener { hasText = Pasteboard.hasStrings }
        Pasteboard.addListener(l)
        onDispose { Pasteboard.removeListener(l) }
    }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    DisposableEffect(lifecycle) {
        val o = LifecycleEventObserver { _, e -> if (e == Lifecycle.Event.ON_RESUME) hasText = Pasteboard.hasStrings }
        lifecycle.addObserver(o)
        onDispose { lifecycle.removeObserver(o) }
    }
    Row(
        Modifier.alpha(if (hasText) 1f else 0.45f)
            .pressable(enabled = live.bound && hasText) {
                Haptics.impact(Haptics.Impact.Light)
                live.pastePhoneClipboard()
            }
            .semanticsLabel("Paste this device's clipboard on the computer")
            .height(30.dp)
            .clip(RoundedCornerShape(8.dp))
            .background(Theme.accent.copy(alpha = 0.12f))
            .padding(horizontal = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Sym("doc.on.clipboard", IosFont.footnote.medium, Theme.accent)
        T("Paste", IosFont.footnote.medium, Theme.accent, maxLines = 1)
    }
}

/** The microphone: tap to start dictating. Lit while listening.
 *  `prominent` sits it on the full-screen page's dark chrome. */
@Composable
fun ScreenMicButton(live: ScreenLiveModel, prominent: Boolean = false, modifier: Modifier = Modifier) {
    val start = rememberDictationStarter(live.dictation)
    val active = live.dictation.isActive
    val side = if (prominent) 30.dp else 36.dp
    Box(
        // Disabled while dictating, which iOS shows at half strength (the
        // accent mic.fill measured at 50% over the glass).
        modifier.size(side).alpha(if (!live.bound) 0.4f else if (active) 0.5f else 1f)
            .clickable(remember { MutableInteractionSource() }, null, enabled = live.bound && !active) {
                Haptics.impact(Haptics.Impact.Light)
                if (DevFlags.dictationSample) { live.dictation.startSample(); return@clickable }
                start()
            }
            .semanticsLabel("Dictate"),
        contentAlignment = Alignment.Center,
    ) {
        Sym(
            if (active) "mic.fill" else "mic",
            if (prominent) IosFont.footnote.semibold else IosFont.body.medium,
            if (active) Theme.accent else Theme.Text.primary,
        )
    }
}

/** Mutes the Mac's sound on the phone; shown while the Mac sends it. */
@Composable
private fun ScreenSoundButton(live: ScreenLiveModel) {
    Box(
        Modifier.size(28.dp)
            .clickable(remember { MutableInteractionSource() }, null) {
                Haptics.selection()
                live.toggleSound()
            }
            .semanticsLabel(if (live.soundMuted) "Unmute" else "Mute"),
        contentAlignment = Alignment.Center,
    ) { Sym(if (live.soundMuted) "speaker.slash.fill" else "speaker.wave.2.fill", IosFont.footnote.medium, Theme.Text.primary) }
}

/** `NavGlyph` for a key on the bar: a tap sends it, held it repeats. */
@Composable
private fun ScreenKeyGlyph(live: ScreenLiveModel, symbol: String, key: String, label: String) {
    Box(
        Modifier.size(36.dp).screenKey(live, key, scale = 1f, dim = 0.5f).semanticsLabel(label),
        contentAlignment = Alignment.Center,
    ) { Sym(symbol, IosFont.body.medium, Theme.Text.primary) }
}
