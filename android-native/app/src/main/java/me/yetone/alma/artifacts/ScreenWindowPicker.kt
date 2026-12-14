// What the phone controls: the computer's whole screen, or one app's window.
// A pill in the status line names it (the app's icon and name, or the
// display), and opens a sheet: each display as a card, then the windows
// front to back as a grid of snapshots. A window picked streams on its own,
// and touches land in it.

package me.yetone.alma.artifacts

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.LinearGradient
import android.graphics.Paint
import android.graphics.RectF
import android.graphics.Shader
import android.graphics.Typeface
import androidx.compose.animation.Crossfade
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import me.yetone.alma.design.BorderedButton
import me.yetone.alma.design.ContentUnavailable
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.IosSheet
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.design.Motion
import me.yetone.alma.design.NavBar
import me.yetone.alma.design.NavCircleButton
import me.yetone.alma.design.NavTitle
import me.yetone.alma.design.Sym
import me.yetone.alma.design.Sys
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.iosBottomInset
import me.yetone.alma.design.medium
import me.yetone.alma.design.pressable
import me.yetone.alma.design.semibold
import me.yetone.alma.support.Haptics

// MARK: - Pill

/** The status line's word on what is controlled: the window's app (its
 *  icon and name) or "Desktop"; a tap opens the picker. `onChrome` sits it
 *  on the full-screen page's glass, which brings its own fill. */
@Composable
fun ScreenTargetPill(
    live: ScreenLiveModel,
    modifier: Modifier = Modifier,
    height: Dp = 26.dp,
    onChrome: Boolean = false,
    /** Icon only (the full-screen bar upright, short of room). */
    compact: Boolean = false,
    onClick: () -> Unit,
) {
    val window = live.window
    val label = if (window != null) "Controlling ${window.app}: ${window.label}" else "Controlling the entire screen"
    Row(
        Modifier
            .pressable {
                Haptics.selection()
                onClick()
            }
            .then(modifier)
            .height(height)
            .clip(CircleShape)
            .then(if (onChrome) Modifier else Modifier.background(Theme.Surface.composer))
            .padding(start = 7.dp, end = 9.dp)
            .animateContentSize(Motion.settleSize)
            .clearAndSetSemantics {
                contentDescription = "$label. Choose what to control"
                role = Role.Button
            },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Crossfade(targetState = window?.id, animationSpec = Motion.snappy(), label = "target-icon") { id ->
            Box(Modifier.size(16.dp), contentAlignment = Alignment.Center) {
                val icon = if (id != null) live.windowIcon else null
                when {
                    icon != null -> Image(icon, null, Modifier.size(16.dp).clip(RoundedCornerShape(4.dp)))
                    id != null -> Sym("macwindow", IosFont.footnote.medium, Theme.Text.primary)
                    else -> Sym("display", IosFont.footnote.medium, Theme.Text.primary)
                }
            }
        }
        if (!compact) T(window?.app ?: "Desktop", IosFont.footnote.medium, Theme.Text.primary, Modifier.widthIn(max = 120.dp), maxLines = 1)
        Sym("chevron.up.chevron.down", IosFont.caption2.semibold, Theme.Text.secondary)
    }
}

// MARK: - Sheet

/** The picker: the entire screen (each display), then the windows. */
@Composable
fun ScreenTargetSheet(live: ScreenLiveModel, wall: Boolean = false, onDismiss: () -> Unit) {
    // The picker holds the session too: the view under the sheet can go
    // while it is up, and the socket must stay open for the list and the choice.
    DisposableEffect(live) {
        live.retain()
        live.requestWindows()
        onDispose { live.release() }
    }

    fun pick(action: () -> Unit) {
        Haptics.selection()
        onDismiss()
        action()
    }

    IosSheet(onDismiss = onDismiss, background = Theme.Surface.grouped) {
        NavBar(
            title = { NavTitle(if (wall) "Windows" else "Control") },
            leading = { NavCircleButton("xmark", contentDescription = "Close") { onDismiss() } },
            trailing = {
                NavCircleButton("arrow.clockwise", contentDescription = "Refresh windows", enabled = !live.windowsLoading) {
                    Haptics.selection()
                    live.requestWindows()
                }
            },
        )
        BoxWithConstraints(Modifier.fillMaxSize()) {
            // Two across on a phone, more as the room widens (a tablet, or
            // the phone on its side).
            val columns = when {
                maxWidth >= 900.dp -> 4
                maxWidth >= 600.dp -> 3
                else -> 2
            }
            val full: (androidx.compose.foundation.lazy.grid.LazyGridItemSpanScope.() -> GridItemSpan) = { GridItemSpan(maxLineSpan) }
            val choices = live.windowChoices
            LazyVerticalGrid(
                columns = GridCells.Fixed(columns),
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 4.dp, bottom = 24.dp + iosBottomInset),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                if (!wall) item(key = "h-screen", span = full) { PickerHeader("Entire Screen") }
                val onFitPhone = live.window == null && live.phoneDisplayOffered && (live.phoneDisplayShown || ScreenFitPhone.on)
                // One monitor and no list: the screen there is, sized when
                // the picture is of it (a window's or virtual display's size would misname it).
                val desk = if (live.window == null && !onFitPhone) live.displaySize else androidx.compose.ui.geometry.Size.Zero
                val displays = live.displays.ifEmpty {
                    listOf(ScreenDisplayChoice(live.displayId ?: -1, "Display", desk.width.toInt(), desk.height.toInt(), true))
                }
                val single = live.displays.isEmpty()
                val selectedDisplay = live.displayId ?: displays.firstOrNull { it.primary }?.id
                if (!wall) items(displays, key = { "d${it.id}" }, span = { GridItemSpan(maxLineSpan) }) { d ->
                    val selected = live.window == null && !onFitPhone && (single || d.id == selectedDisplay)
                    DisplayCard(live, d, selected, current = !onFitPhone && (single || d.id == live.displayId)) {
                        pick { live.chooseDesktop(if (single) null else d.id) }
                    }
                }
                if (!wall && live.phoneDisplayOffered) item(key = "d-fit", span = full) {
                    val fitSize = if (live.phoneDisplayShown) live.displaySize else androidx.compose.ui.geometry.Size.Zero
                    val fitChoice = ScreenDisplayChoice(
                        id = -2,
                        name = "Fit to phone screen",
                        width = fitSize.width.toInt(),
                        height = fitSize.height.toInt(),
                        primary = false,
                    )
                    DisplayCard(live, fitChoice, selected = onFitPhone, current = live.phoneDisplayShown, fallbackSubtitle = "Virtual display") {
                        pick { live.chooseFitPhone() }
                    }
                }
                if (!wall) item(key = "h-windows", span = full) { PickerHeader("Windows", Modifier.padding(top = 10.dp)) }
                val front = ScreenWindowOrb.front(choices)?.id
                when {
                    choices.isNotEmpty() -> items(choices, key = { "w${it.id}" }) { w ->
                        val onClose: (() -> Unit)? = live.windowCloseKind?.let { { live.closeWindow(w.id) } }
                        val mac = live.windowCloseKind == "mac"
                        if (wall) WindowCard(w, selected = front == w.id, mac, onClose) { pick { live.bringForward(w.id) } }
                        else WindowCard(w, selected = live.window?.id == w.id, mac, onClose) { pick { live.choose(w) } }
                    }
                    live.windowsLoading || !live.windowsLoaded && live.windowsError == null ->
                        items(columns * 3, key = { "s$it" }) { WindowSkeleton() }
                    live.windowsError != null -> item(key = "error", span = full) {
                        ContentUnavailable("Couldn't List Windows", "exclamationmark.triangle", live.windowsError, Modifier.padding(vertical = 36.dp)) {
                            BorderedButton("Try Again") { live.requestWindows() }
                        }
                    }
                    else -> item(key = "empty", span = full) {
                        ContentUnavailable(
                            "No Windows",
                            "macwindow",
                            "Open an app on the computer to control just its window.",
                            Modifier.padding(vertical = 36.dp),
                        )
                    }
                }
            }
        }
    }
}

/** Section title, as an inset-grouped list's: headline weight, sentence case. */
@Composable
private fun PickerHeader(text: String, modifier: Modifier = Modifier) {
    T(text, IosFont.headline, Theme.Text.primary, modifier.padding(start = 4.dp, top = 6.dp, bottom = 0.dp), maxLines = 1)
}

/** The ring and badge a chosen card wears. */
@Composable
private fun selectionRing(selected: Boolean): Color {
    val ring by animateColorAsState(if (selected) Theme.accent else Color.Transparent, Motion.snappy(), label = "ring")
    return ring
}

@Composable
private fun CheckBadge(visible: Boolean, modifier: Modifier = Modifier) {
    val a by animateFloatAsState(if (visible) 1f else 0f, Motion.snappy(), label = "badge")
    if (a == 0f) return
    Box(
        modifier.alpha(a).size(22.dp).clip(CircleShape).background(Theme.accent),
        contentAlignment = Alignment.Center,
    ) { Sym("checkmark", 11.dp, Theme.Palette.primaryForeground) }
}

private val CardShape = RoundedCornerShape(18.dp)
private val PreviewShape = RoundedCornerShape(12.dp)

/** One display: a little picture of it (live, when it is the one shown),
 *  its name and size. */
@Composable
private fun DisplayCard(
    live: ScreenLiveModel,
    d: ScreenDisplayChoice,
    selected: Boolean,
    current: Boolean,
    fallbackSubtitle: String? = null,
    onClick: () -> Unit,
) {
    val ring = selectionRing(selected)
    val size = if (d.width > 0) "${d.width} × ${d.height}" else null
    Row(
        Modifier.fillMaxWidth()
            .pressable(scale = 0.97f, dim = 0.9f, onClick = onClick)
            .clip(CardShape)
            .background(Theme.Surface.cell)
            .border(2.dp, ring, CardShape)
            .padding(10.dp)
            .clearAndSetSemantics {
                contentDescription = listOfNotNull(d.name, size ?: fallbackSubtitle, if (d.primary && !current) "main display" else null).joinToString(", ")
                this.selected = selected
                role = Role.Button
            },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        val aspect = if (d.width > 0 && d.height > 0) (d.width.toFloat() / d.height).coerceIn(1f, 2.4f) else 16f / 10f
        Box(
            Modifier.height(44.dp).aspectRatio(aspect).clip(RoundedCornerShape(8.dp)).background(Sys.tertiaryFill),
            contentAlignment = Alignment.Center,
        ) {
            // The live picture stands for the display it is of; a window's
            // picture would misname it.
            val frame = live.frame
            if (current && live.window == null && frame != null) Image(frame, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
            else Sym("display", 20.dp, Theme.Text.secondary)
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T(d.name, IosFont.subheadline.semibold, Theme.Text.primary, maxLines = 1)
            val sub = listOfNotNull(size ?: fallbackSubtitle, if (d.primary && live.displays.size > 1) "Main" else null).joinToString(" · ")
            if (sub.isNotEmpty()) T(sub, IosFont.footnote, Theme.Text.secondary, maxLines = 1)
        }
        CheckBadge(selected)
    }
}

/** One window: its snapshot set in a soft well, then its app and title. */
@Composable
private fun WindowCard(w: ScreenWindowChoice, selected: Boolean, mac: Boolean, onClose: (() -> Unit)?, onClick: () -> Unit) {
    val ring = selectionRing(selected)
    Column(
        Modifier.fillMaxWidth()
            .pressable(scale = 0.97f, dim = 0.9f, onClick = onClick)
            .clip(CardShape)
            .background(Theme.Surface.cell)
            .border(2.dp, ring, CardShape)
            .padding(8.dp)
            .clearAndSetSemantics {
                contentDescription = if (w.title.isEmpty() || w.title == w.app) "${w.app} window" else "${w.app}: ${w.title}"
                this.selected = selected
                role = Role.Button
                if (onClose != null) customActions = listOf(CustomAccessibilityAction("Close window") { onClose(); true })
            },
    ) {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 10f).clip(PreviewShape).background(Sys.quaternaryFill)) {
            val thumb = w.thumb
            if (thumb != null) FittedThumb(thumb, Modifier.align(Alignment.Center).padding(8.dp))
            else Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                Sym("macwindow", 28.dp, Theme.Text.tertiary)
            }
            // The x where that computer has it: a Mac's at the top left,
            // Windows' at the top right (the tick goes across).
            CheckBadge(selected, Modifier.align(if (onClose != null && !mac) Alignment.TopStart else Alignment.TopEnd).padding(6.dp))
            if (onClose != null) CloseButton(mac, Modifier.align(if (mac) Alignment.TopStart else Alignment.TopEnd), onClose)
        }
        Spacer(Modifier.height(8.dp))
        Row(
            Modifier.padding(horizontal = 2.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            AppIcon(w.icon, 20.dp)
            T(w.app, IosFont.subheadline.semibold, Theme.Text.primary, Modifier.weight(1f), maxLines = 1)
        }
        Spacer(Modifier.height(2.dp))
        T(
            w.title.ifEmpty { if (w.width > 0) "${w.width} × ${w.height}" else " " },
            IosFont.footnote,
            Theme.Text.secondary,
            Modifier.padding(horizontal = 2.dp).padding(bottom = 2.dp),
            maxLines = 1,
        )
    }
}

/** A window card's x, drawn as that computer draws it: a Mac's red close
 *  button, or Windows' plain cross. The disc is small; the press area is a
 *  finger's. */
@Composable
private fun CloseButton(mac: Boolean, modifier: Modifier, onClick: () -> Unit) {
    Box(
        modifier.size(44.dp).pressable(scale = 0.9f, dim = 0.8f, onClick = onClick),
        contentAlignment = if (mac) Alignment.TopStart else Alignment.TopEnd,
    ) {
        Box(
            Modifier.padding(6.dp).size(22.dp).clip(CircleShape).background(if (mac) Color(0xFFFF5F57) else Theme.Surface.cell),
            contentAlignment = Alignment.Center,
        ) { Sym("xmark", 10.dp, if (mac) Color(0xCC730D0A) else Theme.Text.primary) }
    }
}

/** The snapshot at its own shape inside the well, its corners softened. */
@Composable
private fun FittedThumb(image: ImageBitmap, modifier: Modifier = Modifier) {
    val aspect = image.width.toFloat() / maxOf(1, image.height)
    BoxWithConstraints(modifier, contentAlignment = Alignment.Center) {
        val room = maxWidth / maxHeight
        val m = if (aspect >= room) Modifier.fillMaxWidth().aspectRatio(aspect) else Modifier.height(maxHeight).aspectRatio(aspect)
        Image(
            image, null,
            m.clip(RoundedCornerShape(6.dp)).border(0.5.dp, Color.Black.copy(alpha = 0.08f), RoundedCornerShape(6.dp)),
            contentScale = ContentScale.FillBounds,
        )
    }
}

@Composable
private fun AppIcon(icon: ImageBitmap?, side: Dp) {
    if (icon != null) Image(icon, null, Modifier.size(side).clip(RoundedCornerShape(side * 0.225f)))
    else Box(Modifier.size(side), contentAlignment = Alignment.Center) { Sym("macwindow", side * 0.8f, Theme.Text.secondary) }
}

/** A card's outline while the list is on its way: the same shape, softly
 *  breathing. */
@Composable
private fun WindowSkeleton() {
    val reduce = LocalReduceMotion.current
    val t = rememberInfiniteTransition(label = "skeleton")
    val pulse by t.animateFloat(
        0.55f, 1f,
        infiniteRepeatable(tween(900, easing = LinearEasing), RepeatMode.Reverse),
        label = "pulse",
    )
    val fill = Sys.quaternaryFill
    Column(
        Modifier.fillMaxWidth().clip(CardShape).background(Theme.Surface.cell).padding(8.dp)
            .alpha(if (reduce) 0.8f else pulse)
            .clearAndSetSemantics { contentDescription = "Loading windows" },
    ) {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 10f).clip(PreviewShape).background(fill))
        Spacer(Modifier.height(8.dp))
        Row(Modifier.padding(horizontal = 2.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Box(Modifier.size(20.dp).clip(RoundedCornerShape(4.5.dp)).background(Sys.tertiaryFill))
            Box(Modifier.width(64.dp).height(12.dp).clip(CircleShape).background(Sys.tertiaryFill))
        }
        Spacer(Modifier.height(7.dp))
        Box(Modifier.padding(start = 2.dp, bottom = 4.dp).fillMaxWidth(0.75f).height(10.dp).clip(CircleShape).background(fill))
    }
}

// MARK: - Screenshot data

/** Windows drawn for ALMA_DEV_SCREEN_WINDOWS runs: a few familiar apps, each
 *  with a made-up icon and snapshot. */
internal object ScreenFakeWindows {
    private class Spec(val app: String, val bundle: String, val title: String, val w: Int, val h: Int, val tint: Int, val tint2: Int, val dark: Boolean, val glyph: String)

    private val specs = listOf(
        Spec("Safari", "com.apple.Safari", "Alma — Release Notes", 1440, 900, 0xFF2F8CFF.toInt(), 0xFF1554C9.toInt(), false, "S"),
        Spec("Xcode", "com.apple.dt.Xcode", "Alma — ChatView.swift", 1512, 945, 0xFF5AB4FF.toInt(), 0xFF1B6FE0.toInt(), true, "X"),
        Spec("Terminal", "com.apple.Terminal", "alma — zsh — 120×36", 1100, 700, 0xFF3A3A3C.toInt(), 0xFF1C1C1E.toInt(), true, ">_"),
        Spec("Notes", "com.apple.Notes", "", 900, 720, 0xFFFFD60A.toInt(), 0xFFF5B800.toInt(), false, "N"),
        Spec("Finder", "com.apple.finder", "Downloads", 1000, 620, 0xFF64C8FF.toInt(), 0xFF2F7BF5.toInt(), false, "F"),
        Spec("Messages", "com.apple.MobileSMS", "Messages", 820, 640, 0xFF5BE37D.toInt(), 0xFF26B74A.toInt(), false, "M"),
    )

    fun make(): List<ScreenWindowChoice> = specs.mapIndexed { i, s ->
        ScreenWindowChoice(
            id = 4100L + i * 17,
            pid = 600 + i,
            app = s.app,
            bundleId = s.bundle,
            title = s.title,
            width = s.w,
            height = s.h,
            displayId = 1,
            focused = i == 0,
            icon = icon(s).asImageBitmap(),
            thumb = thumb(s, i).asImageBitmap(),
        )
    }

    private fun icon(s: Spec): Bitmap {
        val b = Bitmap.createBitmap(64, 64, Bitmap.Config.ARGB_8888)
        val c = Canvas(b)
        val p = Paint(Paint.ANTI_ALIAS_FLAG)
        p.shader = LinearGradient(0f, 0f, 0f, 64f, s.tint, s.tint2, Shader.TileMode.CLAMP)
        c.drawRoundRect(RectF(4f, 4f, 60f, 60f), 14f, 14f, p)
        p.shader = null
        p.color = android.graphics.Color.WHITE
        p.typeface = Typeface.create(Typeface.DEFAULT, Typeface.BOLD)
        p.textSize = if (s.glyph.length > 1) 22f else 30f
        p.textAlign = Paint.Align.CENTER
        c.drawText(s.glyph, 32f, 32f - (p.descent() + p.ascent()) / 2, p)
        return b
    }

    private fun thumb(s: Spec, seed: Int): Bitmap {
        val w = 400
        val h = (400f * s.h / s.w).toInt()
        val b = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
        val c = Canvas(b)
        val p = Paint(Paint.ANTI_ALIAS_FLAG)
        val bg = if (s.dark) android.graphics.Color.rgb(30, 31, 34) else android.graphics.Color.rgb(250, 250, 251)
        val bar = if (s.dark) android.graphics.Color.rgb(44, 45, 49) else android.graphics.Color.rgb(236, 236, 238)
        val ink = if (s.dark) android.graphics.Color.argb(70, 255, 255, 255) else android.graphics.Color.argb(40, 0, 0, 0)
        c.drawColor(bg)
        p.color = bar
        c.drawRect(0f, 0f, w.toFloat(), 26f, p)
        for ((k, col) in listOf(0xFFFF5F57, 0xFFFEBC2E, 0xFF28C840).withIndex()) {
            p.color = col.toInt()
            c.drawCircle(14f + k * 14f, 13f, 4.5f, p)
        }
        when (s.app) {
            "Terminal" -> {
                p.color = android.graphics.Color.rgb(120, 220, 140)
                for (r in 0 until 9) c.drawRect(12f, 40f + r * 16f, 12f + 60f + ((r * 53 + seed * 31) % 220), 48f + r * 16f, p)
            }
            "Xcode" -> {
                p.color = bar
                c.drawRect(0f, 26f, 90f, h.toFloat(), p)
                val palette = listOf(0xFFFC5FA3, 0xFF5DD8FF, 0xFFD0BF69, 0xFFA167E6)
                for (r in 0 until 12) {
                    p.color = palette[r % palette.size].toInt()
                    c.drawRect(104f + (r % 3) * 14f, 38f + r * 15f, 140f + ((r * 37) % 190), 45f + r * 15f, p)
                }
            }
            else -> {
                if (s.app == "Finder" || s.app == "Notes" || s.app == "Messages") {
                    p.color = bar
                    c.drawRect(0f, 26f, 110f, h.toFloat(), p)
                }
                val x0 = if (p.color == bar) 126f else 24f
                p.color = s.tint
                p.alpha = 200
                c.drawRoundRect(RectF(x0, 44f, x0 + 150f, 58f), 7f, 7f, p)
                p.color = ink
                for (r in 0 until 8) c.drawRoundRect(RectF(x0, 76f + r * 18f, x0 + 120f + ((r * 61 + seed * 17) % 140), 84f + r * 18f), 4f, 4f, p)
                if (s.app == "Safari") {
                    p.color = s.tint2
                    p.alpha = 60
                    c.drawRoundRect(RectF(250f, 76f, 376f, 200f), 10f, 10f, p)
                }
            }
        }
        return b
    }
}
