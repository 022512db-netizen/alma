// The laptop layout's bottom half, a laptop's deck: a strip of controls
// along the hinge (settings, the Mac's input source and emoji, brightness,
// volume, the deck's own light or dark), the keys with the Mac's top row,
// and a dock at the bottom (zoom, the Mac's apps, Trackpad ⇄ Keyboard, the
// mic). The trackpad takes the keys' place rather than a strip under
// them, so either has the whole room; zoom is a pad of its own where two
// fingers up and down zoom the picture in the lid. iOS: ScreenLaptopDeck.swift.

package me.yetone.alma.artifacts

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandHorizontally
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkHorizontally
import androidx.compose.animation.core.Animatable
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.layout
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.zIndex
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.animation.scaleIn
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Job
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.IosMenu
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.design.MenuItem
import me.yetone.alma.design.Motion
import me.yetone.alma.design.Sym
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.medium
import me.yetone.alma.design.pressable
import me.yetone.alma.design.semibold
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.L10n
import kotlin.math.exp
import kotlin.math.max
import kotlin.math.min

/** What the deck's middle is. */
enum class ScreenDeckMode {
    Keys, Trackpad, Zoom;

    val raw: String get() = name.lowercase()

    companion object {
        const val KEY = "screen.deckMode"
        fun of(raw: String?): ScreenDeckMode = entries.firstOrNull { it.raw == raw } ?: Keys
    }
}

/** Zooming the lid's picture from the deck: about a point of the picture
 *  (the pointer), which stays where it is in the box as far as the edges
 *  let it. The box is ScreenStage's: the picture fitted to the room, the
 *  box it shows through growing with the zoom up to the room, centred. */
object ScreenDeckZoom {
    /** Under this the picture is simply back at 1×. */
    const val FLOOR = 1.03f

    private class Layout(val fit: Size, val viewport: Size)

    private fun layout(aspect: Float, room: Size, scale: Float): Layout {
        val fit = screenStageFit(aspect, room)
        return Layout(fit, Size(min(room.width, fit.width * scale), min(room.height, fit.height * scale)))
    }

    /** `z` taken to `scale` about `anchor`, a fraction (0…1) of the
     *  picture, for a picture `aspect` wide laid out in `room` (the lid). */
    fun zoom(z: PageZoom, scale: Float, anchor: Offset, aspect: Float, room: Size): PageZoom {
        val s = scale.coerceIn(1f, PageTouchSurface.maxScale)
        if (s < FLOOR || room.width <= 0 || room.height <= 0) return PageZoom()
        val from = max(z.scale, 1f)
        val old = layout(aspect, room, from)
        val new = layout(aspect, room, s)
        // The anchor's place in the room: the box is centred in it.
        val placeX = (room.width - old.viewport.width) / 2 + z.offset.x + anchor.x * old.fit.width * from
        val placeY = (room.height - old.viewport.height) / 2 + z.offset.y + anchor.y * old.fit.height * from
        val x = placeX - (room.width - new.viewport.width) / 2 - anchor.x * new.fit.width * s
        val y = placeY - (room.height - new.viewport.height) / 2 - anchor.y * new.fit.height * s
        return PageZoom(s, Offset(
            clamp(x, new.viewport.width - new.fit.width * s),
            clamp(y, new.viewport.height - new.fit.height * s),
        ))
    }

    /** An offset keeps the picture over the whole box: never past its
     *  top-left (0), never short of its bottom-right (`least`). */
    fun clamp(v: Float, least: Float): Float = min(max(v, min(0f, least)), 0f)

    /** Where the pointer is, as a fraction of the picture; the middle when
     *  the picture's size isn't known yet. */
    fun anchor(display: Size, cursor: Offset): Offset {
        if (display.width <= 0 || display.height <= 0) return Offset(0.5f, 0.5f)
        return Offset((cursor.x / display.width).coerceIn(0f, 1f), (cursor.y / display.height).coerceIn(0f, 1f))
    }

    /** Two fingers on the zoom pad: up zooms in, down out. `by` is what
     *  they would scroll, in the display's points; `picture` is the lid's
     *  picture at 1× (dp). The new scale. */
    fun scaleBy(z: PageZoom, by: Offset, picture: Size, display: Size): Float {
        val k = if (display.width > 0 && picture.width > 0) picture.width / display.width else 1f
        val finger = by.y * k * max(z.scale, 1f)
        return max(z.scale, 1f) * exp(finger / 160f)
    }

    /** One window per app, front to back. */
    fun apps(choices: List<ScreenWindowChoice>, count: Int): List<ScreenWindowChoice> {
        val seen = HashSet<String>()
        val out = ArrayList<ScreenWindowChoice>()
        for (c in choices) {
            if (out.size >= count) break
            if (seen.add(c.bundleId ?: c.app)) out.add(c)
        }
        return out
    }

    /** How many app icons fit left of the dock's centred pill. */
    fun appCount(keyboardWidth: Float, side: Float, icon: Float, pillWidth: Float): Int {
        val room = keyboardWidth / 2 - pillWidth / 2 - side - 8 - 12 - 10
        return (room / (icon + 6)).toInt().coerceIn(0, 5)
    }
}

/** The lid's picture box, as the page last laid it out: what the deck's
 *  zoom is measured in. Read at the moment of a gesture, not drawn. */
internal class ScreenLidGeometry {
    var room: Size = Size.Zero
    var aspect: Float = 16f / 9f
    /** The lid's picture at 1× (dp). */
    val picture: Size get() = screenStageFit(aspect, room)

    /** The box the picture shows through at `scale`: it grows with the
     *  zoom up to the room. */
    fun viewport(scale: Float): Size {
        val fit = picture
        val s = max(scale, 1f)
        return Size(min(room.width, fit.width * s), min(room.height, fit.height * s))
    }
}

@Composable
internal fun ScreenLaptopDeck(
    live: ScreenLiveModel,
    lid: ScreenLidGeometry,
    /** The lid's zoom. */
    zoom: PageZoom,
    onZoom: (PageZoom) -> Unit,
    /** Under the deck: the navigation bar, in dp. */
    bottomInset: Float,
    onControl: () -> Unit,
    onLeave: () -> Unit,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
) {
    var modeRaw by remember { mutableStateOf(DevFlags.env("ALMA_DEV_DECK_MODE") ?: Defaults.string(ScreenDeckMode.KEY)) }
    val mode = ScreenDeckMode.of(modeRaw)
    /** The deck's own look ("light", "dark"), or the page's (""). */
    var look by remember { mutableStateOf(DevFlags.env("ALMA_DEV_DECK_LOOK") ?: Defaults.string("screen.deckLook") ?: "") }
    val pageDark = LocalDark.current
    val dark = when (look) {
        "light" -> false
        "dark" -> true
        else -> pageDark
    }
    /** The mode zoom came from, to go back to. */
    var beforeZoom by remember { mutableStateOf(ScreenDeckMode.Keys) }
    /** The stepper (brightness, volume) that is open, if any. */
    var stepper by remember { mutableStateOf<String?>(null) }
    /** Lights up row by row as the deck comes. */
    var lit by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { lit = true }
    LaunchedEffect(live.windowsSupported) {
        if (live.windowsSupported && live.windowChoices.isEmpty()) live.requestWindows()
    }
    // The newest zoom, ahead of the page's next composition: two scroll
    // steps between frames build on each other.
    val zoomNow = remember { arrayOf(zoom) }
    zoomNow[0] = zoom
    fun setZoom(z: PageZoom) {
        zoomNow[0] = z
        onZoom(z)
    }
    val dictating = live.dictation.state != Dictation.State.Idle
    val mac = live.mediaKeysOffered

    fun setMode(new: ScreenDeckMode) {
        Haptics.selection()
        if (new == ScreenDeckMode.Zoom) beforeZoom = if (mode == ScreenDeckMode.Zoom) ScreenDeckMode.Keys else mode
        stepper = null
        modeRaw = new.raw
        Defaults.set(ScreenDeckMode.KEY, new.raw)
    }

    /** The pad's pinch, on the lid: only its scale is taken, about the
     *  pointer, in the lid's room (the pad's own box is another size). */
    fun lidZoom(z: PageZoom) {
        val now = zoomNow[0]
        val anchor = ScreenDeckZoom.anchor(live.displaySize, live.cursor)
        // The same scale is the pad keeping the pointer in view: its pan stands.
        val from = if (z.scale == now.scale) z else now
        setZoom(ScreenDeckZoom.zoom(from, z.scale, anchor, lid.aspect, lid.room))
    }

    fun zoomBy(by: Offset) {
        val now = zoomNow[0]
        val scale = ScreenDeckZoom.scaleBy(now, by, lid.picture, live.displaySize)
        setZoom(ScreenDeckZoom.zoom(now, scale, ScreenDeckZoom.anchor(live.displaySize, live.cursor), lid.aspect, lid.room))
    }

    CompositionLocalProvider(LocalDark provides dark) {
        BoxWithConstraints(modifier.fillMaxSize().testTag("laptop.deck")) {
            val m = ScreenLaptopMetrics.of(maxWidth.value, max(0f, maxHeight.value - bottomInset))
            val shape = RoundedCornerShape(topStart = 16.dp, topEnd = 16.dp)
            Box(Modifier.fillMaxSize().deckBacklight(lit, 0).background(Theme.Deck.base.value, shape))
            Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally) {
                if (m.strip > 0) {
                    Box(
                        Modifier.padding(top = m.top.dp).size(m.keyboardWidth.dp, m.strip.dp).deckBacklight(lit, 0),
                        contentAlignment = Alignment.Center,
                    ) {
                        val fade = tween<Float>(180, easing = Motion.enter)
                        Crossfade(dictating, animationSpec = fade, label = "deck-strip") { words ->
                            if (words) DeckDictation(live)
                            else DeckStrip(
                                live, mac, dark, stepper, { stepper = it },
                                onControl = onControl, onLeave = onLeave, onClose = onClose,
                                onLook = { look = if (dark) "light" else "dark"; Defaults.set("screen.deckLook", look) },
                            )
                        }
                    }
                }
                Box(
                    Modifier.padding(top = (if (m.strip > 0) m.gap else m.top).dp).size(m.areaWidth.dp, m.areaHeight.dp),
                    contentAlignment = Alignment.TopCenter,
                ) {
                    Crossfade(mode, animationSpec = tween(150, easing = Motion.enter), label = "deck-middle") { shown ->
                        when (shown) {
                            ScreenDeckMode.Keys -> ScreenLaptopKeyboard(live, m, lit, orderBase = 1)
                            ScreenDeckMode.Trackpad -> DeckPad(
                                live, lid, zoom, ::lidZoom, Modifier.deckBacklight(lit, 1),
                                hint = "Tap to click · Two fingers scroll · Pinch to zoom",
                            )
                            ScreenDeckMode.Zoom -> DeckPad(
                                live, lid, zoom, ::lidZoom, Modifier.deckBacklight(lit, 1),
                                hint = "Two fingers up to zoom in, down to zoom out",
                                onScroll = ::zoomBy,
                                onReset = if (zoom.scale > 1f) ({ Haptics.selection(); setZoom(PageZoom()) }) else null,
                            )
                        }
                    }
                }
                if (m.dock > 0) {
                    DeckDock(
                        live, m, mode,
                        Modifier.padding(top = m.gap.dp).size(m.keyboardWidth.dp, m.dock.dp).deckBacklight(lit, if (m.function) 7 else 6),
                        onZoomMode = { setMode(if (mode == ScreenDeckMode.Zoom) beforeZoom else ScreenDeckMode.Zoom) },
                        onSwitch = { setMode(if (mode == ScreenDeckMode.Keys) ScreenDeckMode.Trackpad else ScreenDeckMode.Keys) },
                        onMic = { stepper = null },
                    )
                }
            }
            // Short of a strip, the words go over the top of the keys.
            if (m.strip == 0f) {
                AnimatedVisibility(
                    dictating,
                    Modifier.align(Alignment.TopCenter).padding(top = m.top.dp).width(m.keyboardWidth.dp),
                    enter = fadeIn(tween(180, easing = Motion.enter)),
                    exit = fadeOut(tween(130, easing = Motion.enter)),
                ) { DeckDictation(live) }
            }
        }
    }
}

@Composable
private fun DeckDictation(live: ScreenLiveModel) {
    DictationPill(live.dictation, onSend = { live.type(it) }, modifier = Modifier.fillMaxWidth().testTag("laptop.dictation"))
}

// MARK: - Strip

@Composable
private fun DeckStrip(
    live: ScreenLiveModel,
    mac: Boolean,
    dark: Boolean,
    stepper: String?,
    onStepper: (String?) -> Unit,
    onControl: () -> Unit,
    onLeave: () -> Unit,
    onClose: () -> Unit,
    onLook: () -> Unit,
) {
    Row(Modifier.fillMaxSize(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        DeckSettings(live, onControl, onLeave, onClose)
        if (mac) {
            DeckRoundButton("globe", "Input Source", "laptop.inputSource") { live.rawKey("ctrl+space") }
            DeckRoundButton("face.smiling", "Emoji & Symbols", "laptop.emoji") { live.rawKey("ctrl+cmd+space") }
        }
        Spacer(Modifier.weight(1f))
        if (mac) {
            DeckStepper("brightness", "sun.max.fill", "Brightness", "brightnessdown", "brightnessup", live, stepper, onStepper)
            DeckStepper("volume", "speaker.wave.2.fill", "Volume", "sounddown", "soundup", live, stepper, onStepper)
        }
        DeckRoundButton("circle.lefthalf.filled", if (dark) "Light Keyboard" else "Dark Keyboard", "laptop.look", onLook)
    }
}

@Composable
private fun DeckSettings(live: ScreenLiveModel, onControl: () -> Unit, onLeave: () -> Unit, onClose: () -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        Box(
            Modifier.testTag("laptop.settings").deckLabel("Settings")
                .pressable { Haptics.selection(); open = true },
        ) { DeckRound("gearshape.fill") }
        IosMenu(
            open, { open = false },
            buildList {
                if (live.windowsSupported || live.displays.size > 1) add(MenuItem("Control…", "macwindow.on.rectangle") { onControl() })
                add(MenuItem(
                    "Quality", "gauge.with.dots.needle.33percent",
                    children = ScreenQuality.entries.map { q ->
                        MenuItem(q.title, checked = q == live.quality, subtitle = q.detail) {
                            Haptics.selection()
                            live.chooseQuality(q)
                        }
                    },
                ))
                add(MenuItem("Leave Laptop Layout", "rectangle.portrait") { onLeave() })
                add(MenuItem.Divider)
                add(MenuItem("Close", "xmark", destructive = true) { onClose() })
            },
            alignment = Alignment.TopStart,
        )
    }
}

/** A round control on the deck. */
@Composable
private fun DeckRound(symbol: String, side: Float = 30f, on: Boolean = false) {
    Box(
        Modifier.size(side.dp).clip(CircleShape)
            .background(if (on) Theme.Deck.mic.value else Theme.Deck.control.value)
            .then(if (on) Modifier else Modifier.border(0.5.dp, Theme.Deck.padEdge.value, CircleShape)),
        contentAlignment = Alignment.Center,
    ) { Sym(symbol, (side * 0.42f).dp, if (on) Theme.Deck.onMic.value else Theme.Deck.controlFg.value) }
}

@Composable
private fun DeckRoundButton(symbol: String, label: String, id: String, action: () -> Unit) {
    Box(
        Modifier.testTag(id).deckLabel(label).pressable {
            Haptics.selection()
            action()
        },
    ) { DeckRound(symbol) }
}

/** Brightness or volume: one round button that opens into − symbol +,
 *  and closes again a few seconds after the last step. Held, a step
 *  repeats. */
@Composable
private fun DeckStepper(
    id: String,
    symbol: String,
    label: String,
    down: String,
    up: String,
    live: ScreenLiveModel,
    open: String?,
    onOpen: (String?) -> Unit,
) {
    val expanded = open == id
    var poked by remember { mutableIntStateOf(0) }
    val onOpenNow = rememberUpdatedState(onOpen)
    LaunchedEffect(expanded, poked) {
        if (!expanded) return@LaunchedEffect
        delay(3000)
        onOpenNow.value(null)
    }
    val reduce = LocalReduceMotion.current
    // Opening is a change of shape on screen: strong ease-in-out.
    val enter = if (reduce) fadeIn(tween(150)) else expandHorizontally(tween(220, easing = Motion.move)) + fadeIn(tween(220, easing = Motion.move))
    val exit = if (reduce) fadeOut(tween(120)) else shrinkHorizontally(tween(180, easing = Motion.move)) + fadeOut(tween(150, easing = Motion.move))

    Row(
        Modifier.height(30.dp).clip(CircleShape).background(Theme.Deck.control.value)
            .border(0.5.dp, Theme.Deck.padEdge.value, CircleShape),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        AnimatedVisibility(expanded, enter = enter, exit = exit) {
            DeckStep("minus", "$label Down", "laptop.$id.down") { live.rawKey(down); poked++ }
        }
        Box(
            Modifier.size(30.dp).testTag("laptop.$id").deckLabel(label).pressable {
                Haptics.selection()
                onOpen(if (expanded) null else id)
            },
            contentAlignment = Alignment.Center,
        ) { Sym(symbol, 12.5.dp, Theme.Deck.controlFg.value) }
        AnimatedVisibility(expanded, enter = enter, exit = exit) {
            DeckStep("plus", "$label Up", "laptop.$id.up") { live.rawKey(up); poked++ }
        }
    }
}

/** − or + in a stepper: goes as the finger lands, and repeats while held. */
@Composable
private fun DeckStep(glyph: String, label: String, id: String, step: () -> Unit) {
    val stepNow = rememberUpdatedState(step)
    var down by remember { mutableStateOf(false) }
    val spoken = label.split(" ").joinToString(" ") { L10n.tr(it) }
    Box(
        Modifier.size(34.dp, 30.dp).testTag(id)
            .alpha(if (down) 0.6f else 1f)
            .semantics {
                contentDescription = spoken
                role = Role.Button
                onClick { stepNow.value(); true }
            }
            .pointerInput(Unit) {
                coroutineScope {
                    awaitEachGesture {
                        awaitFirstDown(requireUnconsumed = false).consume()
                        down = true
                        Haptics.selection()
                        stepNow.value()
                        val repeater: Job = launch {
                            delay(450)
                            while (isActive) {
                                stepNow.value()
                                delay(120)
                            }
                        }
                        try {
                            do {
                                val e = awaitPointerEvent()
                                e.changes.forEach { it.consume() }
                            } while (e.changes.any { it.pressed })
                        } finally {
                            repeater.cancel()
                            down = false
                        }
                    }
                }
            },
        contentAlignment = Alignment.Center,
    ) { Sym(glyph, 12.dp, Theme.Deck.legend.value) }
}

// MARK: - Middle

/** The palm rest's trackpad standing in for the keys: the picture's mouse
 *  mode on a pad of its own. One finger moves the pointer, a tap clicks,
 *  two fingers tap a right-click and slide to scroll, hold then slide
 *  drags, a pinch zooms the lid. */
@Composable
private fun DeckPad(
    live: ScreenLiveModel,
    lid: ScreenLidGeometry,
    zoom: PageZoom,
    onZoom: (PageZoom) -> Unit,
    modifier: Modifier,
    hint: String,
    /** Two fingers sliding, in place of a scroll (the zoom pad). */
    onScroll: ((Offset) -> Unit)? = null,
    /** Back to 1×, offered while zoomed in. */
    onReset: (() -> Unit)? = null,
) {
    val shape = RoundedCornerShape(14.dp)
    val picture = lid.picture
    Box(
        modifier.fillMaxSize().clip(shape).background(Theme.Deck.pad.value, shape)
            .border(1.dp, Theme.Deck.padEdge.value, shape)
            .testTag("screen.trackpad").deckLabel("Trackpad"),
        contentAlignment = Alignment.Center,
    ) {
        T(hint, IosFont.footnote, Theme.Deck.hint.value, modifier = Modifier.padding(horizontal = 24.dp), align = TextAlign.Center)
        ScreenTrackpad(
            live = live,
            size = picture,
            viewport = lid.viewport(zoom.scale),
            zoom = zoom,
            onZoom = onZoom,
            modifier = Modifier.fillMaxSize(),
            onScroll = onScroll,
        )
        if (onReset != null) {
            Box(
                Modifier.align(Alignment.BottomCenter).padding(bottom = 10.dp).height(28.dp)
                    .testTag("laptop.zoomReset").deckLabel("Actual Size")
                    .pressable(onClick = onReset)
                    .clip(CircleShape).background(Theme.Deck.control.value).padding(horizontal = 12.dp),
                contentAlignment = Alignment.Center,
            ) { T("1×", IosFont.footnote.semibold, Theme.Deck.legend.value) }
        }
        // Its right edge scrolls, as a laptop trackpad's edge does.
        if (picture.width > 0 && onScroll == null && live.displaySize.width > 0) {
            ScreenScrollStrip(live, live.displaySize.width / picture.width, Modifier.align(Alignment.CenterEnd))
        }
    }
}

// MARK: - Dock

@Composable
private fun DeckDock(
    live: ScreenLiveModel,
    m: ScreenLaptopMetrics,
    mode: ScreenDeckMode,
    modifier: Modifier,
    onZoomMode: () -> Unit,
    onSwitch: () -> Unit,
    onMic: () -> Unit,
) {
    val side = min(m.dock - 8, 40f)
    val icon = side - 12
    val pillWidth = 124f
    // The apps keep left of the centred pill.
    val count = ScreenDeckZoom.appCount(m.keyboardWidth, side, icon, pillWidth)
    Box(modifier, contentAlignment = Alignment.Center) {
        // Magnified, the apps rise over the pill.
        Row(Modifier.fillMaxSize().zIndex(1f), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Box(
                Modifier.testTag("laptop.zoom").deckLabel("Zoom").pressable(onClick = onZoomMode),
            ) { DeckRound("plus.magnifyingglass", side, on = mode == ScreenDeckMode.Zoom) }
            DeckApps(live, count, icon, side)
            Spacer(Modifier.weight(1f))
            DeckMic(live, side, onMic)
        }
        val keys = mode == ScreenDeckMode.Keys
        Row(
            Modifier.size(pillWidth.dp, side.dp).testTag("laptop.modeSwitch")
                .pressable(onClick = onSwitch)
                .clip(CircleShape).background(Theme.Deck.control.value)
                .border(0.5.dp, Theme.Deck.padEdge.value, CircleShape),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
        ) {
            Sym(if (keys) "rectangle.and.hand.point.up.left" else "keyboard", 13.dp, Theme.Deck.legend.value)
            T(if (keys) "Trackpad" else "Keyboard", IosFont.subheadline.medium, Theme.Deck.legend.value, maxLines = 1)
        }
    }
}

/**
 * The Mac's apps with a window, as the Mac's Dock: a finger on them
 * magnifies the icons under it, sliding runs along them (a tick and the
 * app's name at each), and letting go brings the one under it forward. A
 * tap did nothing to look at, and the row was there to be run along
 * (photo, 2026-12-03 02:44; iOS's ScreenDockApps).
 */
@Composable
private fun DeckApps(live: ScreenLiveModel, count: Int, icon: Float, height: Float) {
    val front = ScreenDeckZoom.apps(live.windowChoices, count)
    if (front.isEmpty()) return
    // The icons keep their places as the Mac's windows change order.
    var order by remember { mutableStateOf(listOf<String>()) }
    val keys = front.map(ScreenDock::key)
    LaunchedEffect(keys) { order = order.filter { it in keys } + keys.filter { it !in order } }
    val shown = ScreenDock.steady(front, order)
    val still = LocalReduceMotion.current
    var finger by remember { mutableStateOf<Float?>(null) }
    var picked by remember { mutableStateOf<Int?>(null) }
    var touching by remember { mutableStateOf(false) }
    val magnify = remember { Animatable(0f) }
    val scope = rememberCoroutineScope()
    val latest by rememberUpdatedState(shown)
    val s = ScreenDock.scales(shown.size, icon, if (still) null else finger, magnify.value)
    val dx = ScreenDock.shifts(s, icon)
    val fill = Theme.Deck.control.value
    val edge = Theme.Deck.padEdge.value

    fun choose(c: ScreenWindowChoice) {
        Haptics.impact(Haptics.Impact.Light)
        live.openDockApp(c)
    }

    Box(Modifier.zIndex(1f)) {
        Row(
            Modifier.height(height.dp).testTag("laptop.apps")
                // Grows with the icons, toward the pill, as the Mac's Dock does.
                .drawBehind {
                    val w = (ScreenDock.width(shown.size, icon) + s.sumOf { (icon * (it - 1f)).toDouble() }.toFloat()).dp.toPx()
                    val r = CornerRadius(size.height / 2)
                    drawRoundRect(fill, size = Size(w, size.height), cornerRadius = r)
                    val line = 0.5.dp.toPx()
                    drawRoundRect(
                        edge, topLeft = Offset(line / 2, line / 2), size = Size(w - line, size.height - line),
                        cornerRadius = CornerRadius(size.height / 2 - line / 2), style = Stroke(line),
                    )
                }
                .pointerInput(icon, height) {
                    awaitEachGesture {
                        val down = awaitFirstDown()
                        val px = density
                        fun move(x: Float) {
                            // Followed as it is, unanimated: the finger moves the swell.
                            finger = x / px
                            val i = ScreenDock.pick(latest.size, icon, x / px)
                            if (picked != i) {
                                picked = i
                                Haptics.selection()
                            }
                        }
                        touching = true
                        scope.launch { magnify.animateTo(1f, tween(200, easing = Motion.enter)) }
                        move(down.position.x)
                        down.consume()
                        var last = down.position
                        var done = false
                        try {
                            while (true) {
                                val ch = awaitPointerEvent().changes.firstOrNull { it.id == down.id } ?: break
                                last = ch.position
                                if (!ch.pressed) {
                                    done = true
                                    break
                                }
                                move(last.x)
                                ch.consume()
                            }
                        } finally {
                            touching = false
                            // Slid down off the dock: nothing opens.
                            if (done && last.y / px < height + 28) {
                                latest.getOrNull(ScreenDock.pick(latest.size, icon, last.x / px))?.let { choose(it) }
                            }
                            scope.launch {
                                magnify.animateTo(0f, tween(180, easing = Motion.enter))
                                if (!touching) {
                                    finger = null
                                    picked = null
                                }
                            }
                        }
                    }
                }
                .padding(horizontal = ScreenDock.PAD.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(ScreenDock.GAP.dp),
        ) {
            shown.forEachIndexed { i, c ->
                Box(
                    Modifier.size(icon.dp).zIndex(s[i])
                        .graphicsLayer {
                            scaleX = s[i]
                            scaleY = s[i]
                            transformOrigin = TransformOrigin(0.5f, 1f)
                            translationX = dx[i] * density
                            translationY = -(s[i] - 1) * ScreenDock.LIFT * density
                            // Reduce Motion: nothing grows; the one under the finger stays bright.
                            alpha = if (still && touching && picked != i) 0.45f else 1f
                        }
                        .semantics {
                            contentDescription = c.app
                            role = Role.Button
                            onClick { choose(c); true }
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    val image = c.icon
                    if (image != null) {
                        Image(image, null, Modifier.fillMaxSize(), filterQuality = FilterQuality.High)
                    } else {
                        val shape = RoundedCornerShape((icon * 0.22f).dp)
                        Box(Modifier.fillMaxSize().clip(shape).background(Theme.Deck.key.value, shape), contentAlignment = Alignment.Center) {
                            androidx.compose.foundation.text.BasicText(
                                c.app.take(1),
                                style = TextStyle(color = Theme.Deck.legend.value, fontSize = (icon * 0.5f).sp, fontWeight = FontWeight.SemiBold),
                            )
                        }
                    }
                }
            }
        }
        // The app under the finger, named above it.
        val i = picked
        if (i != null && i in shown.indices) {
            val top = height / 2 + icon / 2 - icon * s[i] - (s[i] - 1) * ScreenDock.LIFT
            val x = ScreenDock.center(i, icon) + dx[i]
            Box(
                Modifier.zIndex(2f)
                    .layout { measurable, _ ->
                        val p = measurable.measure(Constraints())
                        layout(0, 0) { p.place((x.dp.roundToPx() - p.width / 2), ((top - 16).dp.roundToPx() - p.height / 2)) }
                    }
                    .graphicsLayer { alpha = magnify.value }
                    .clip(CircleShape).background(Theme.Deck.control.value, CircleShape)
                    .border(0.5.dp, Theme.Deck.padEdge.value, CircleShape)
                    .padding(horizontal = 8.dp, vertical = 4.dp)
                    .clearAndSetSemantics {},
            ) {
                T(shown[i].app, IosFont.caption.medium, Theme.Deck.legend.value, maxLines = 1)
            }
        }
        // Why the app last chosen didn't come, over the dock for a moment.
        var said by remember { mutableStateOf("") }
        val notice = live.dockNotice
        if (notice != null) said = notice
        AnimatedVisibility(
            visible = notice != null && picked == null,
            modifier = Modifier.zIndex(2f).layout { measurable, _ ->
                val p = measurable.measure(Constraints(maxWidth = 260.dp.roundToPx()))
                layout(0, 0) { p.place(0, -(p.height + 8.dp.roundToPx())) }
            },
            enter = fadeIn(tween(200, easing = Motion.enter)) + scaleIn(tween(200, easing = Motion.enter), initialScale = 0.95f, transformOrigin = TransformOrigin(0f, 1f)),
            exit = fadeOut(tween(150, easing = Motion.enter)),
        ) {
            Box(
                Modifier.clip(RoundedCornerShape(12.dp)).background(Theme.Deck.control.value, RoundedCornerShape(12.dp))
                    .border(0.5.dp, Theme.Deck.padEdge.value, RoundedCornerShape(12.dp))
                    .padding(horizontal = 10.dp, vertical = 6.dp)
                    .testTag("laptop.apps.notice"),
            ) {
                T(said, IosFont.caption.medium, Theme.Deck.legend.value, maxLines = 2)
            }
        }
    }
}

/** The dock's magnification, as the Mac's Dock's (iOS's ScreenDockApps). */
object ScreenDock {
    const val GAP = 6f
    const val PAD = 6f
    /** The icon under the finger, this many times its size. */
    const val PEAK = 1.85f
    /** How far the swell reaches, in icons either side. */
    const val REACH = 2.3f
    /** A magnified icon rises this far per size it grew. */
    const val LIFT = 6f

    fun key(c: ScreenWindowChoice): String = c.bundleId ?: c.app

    /** The apps in the order they first came, new ones after. */
    fun steady(apps: List<ScreenWindowChoice>, order: List<String>): List<ScreenWindowChoice> {
        val byKey = LinkedHashMap<String, ScreenWindowChoice>()
        for (c in apps) byKey.putIfAbsent(key(c), c)
        return order.mapNotNull { byKey[it] } + apps.filter { key(it) !in order }
    }

    /** Where icon `i`'s middle is, unmagnified, from the row's leading edge. */
    fun center(i: Int, icon: Float): Float = PAD + icon / 2 + i * (icon + GAP)

    /** The icon nearest `x`, the end ones past the ends. */
    fun pick(count: Int, icon: Float, x: Float): Int {
        if (count <= 0) return 0
        val i = Math.round((x - center(0, icon)) / (icon + GAP))
        return i.coerceIn(0, count - 1)
    }

    /** Each icon's size: a bell under the finger, held to the row. */
    fun scales(count: Int, icon: Float, finger: Float?, magnify: Float): List<Float> {
        if (count <= 0 || finger == null || magnify <= 0f) return List(count) { 1f }
        val at = finger.coerceIn(center(0, icon), center(count - 1, icon))
        return List(count) { i ->
            val d = kotlin.math.abs(at - center(i, icon)) / (icon + GAP)
            if (d >= REACH) 1f else 1f + (PEAK - 1f) * magnify * (1f + kotlin.math.cos(Math.PI.toFloat() * d / REACH)) / 2f
        }
    }

    /**
     * How far each icon moves aside so the grown ones do not overlap: the
     * row keeps its leading end (the zoom button beside it) and spreads
     * toward the pill.
     */
    fun shifts(scales: List<Float>, icon: Float): List<Float> {
        var before = 0f
        return scales.map { s ->
            val e = icon * (s - 1f)
            val out = before + e / 2f
            before += e
            out
        }
    }

    /** The row's width as it rests, padding included. */
    fun width(count: Int, icon: Float): Float = 2 * PAD + count * icon + max(count - 1, 0) * GAP
}

@Composable
private fun DeckMic(live: ScreenLiveModel, side: Float, onTap: () -> Unit) {
    val start = rememberDictationStarter(live.dictation)
    val active = live.dictation.isActive
    Box(
        Modifier.size(side.dp).alpha(if (live.bound) 1f else 0.4f).testTag("laptop.mic").deckLabel("Dictate")
            .pressable(enabled = live.bound && !active) {
                Haptics.impact(Haptics.Impact.Light)
                onTap()
                if (DevFlags.dictationSample) live.dictation.startSample() else start()
            }
            .clip(CircleShape).background(Theme.Deck.mic.value),
        contentAlignment = Alignment.Center,
    ) {
        if (active) {
            LevelMeter(live.dictation.level, true, Theme.Deck.onMic.value, Modifier.size((side * 0.45f).dp, (side * 0.38f).dp))
        } else {
            Sym("mic.fill", (side * 0.4f).dp, Theme.Deck.onMic.value)
        }
    }
}

/** TalkBack's name for a deck control, in the UI language. */
private fun Modifier.deckLabel(label: String): Modifier = semantics { contentDescription = L10n.tr(label) }
