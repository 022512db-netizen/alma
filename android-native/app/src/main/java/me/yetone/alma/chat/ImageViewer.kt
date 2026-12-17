// Full-screen image viewer. Pinch and double-tap to zoom, drag to pan
// when zoomed, pull down to dismiss when not, swipe sideways to the
// conversation's other images. Share and Save to Photos
// live in the chrome, which fades out while the reader is zooming.
// Port of Chat/ImageViewer.swift.

package me.yetone.alma.chat

import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.AnimationSpec
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import dev.chrisbanes.haze.hazeSource
import me.yetone.alma.design.backdropGlass
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerInputChange
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogWindowProvider
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.AlertButton
import me.yetone.alma.design.IosAlert
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.design.Motion
import me.yetone.alma.design.Spinner
import me.yetone.alma.design.Sym
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.floatingChrome
import me.yetone.alma.design.pressable
import me.yetone.alma.design.semibold
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.ImageCache
import java.io.File
import java.util.UUID
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt

/** Whoever wants to open an image drops it here; ChatView presents it. */
@Stable
class Lightbox {
    data class Item(
        val id: String = UUID.randomUUID().toString(),
        val image: Bitmap,
        val url: String,
        /** Open straight into Annotate & Edit (screenshot runs). */
        val startAnnotating: Boolean = false,
        /** The images a swipe pages through, `url` among them. */
        val urls: List<String> = emptyList(),
    )

    var item: Item? by mutableStateOf(null)
    /** An annotated image on its way to the message being written. */
    var draft: Draft? by mutableStateOf(null)
    class Draft(val result: ImageAnnotation.Result, val id: String = UUID.randomUUID().toString())
    /** The conversation's images in reading order, asked for when one opens. */
    var gallery: () -> List<String> = { emptyList() }

    fun show(image: Bitmap, url: String, annotating: Boolean = false) {
        Haptics.selection()
        val urls = gallery()
        item = Item(image = image, url = url, startAnnotating = annotating, urls = if (urls.contains(url)) urls else listOf(url))
    }
}

val LocalLightbox = staticCompositionLocalOf<Lightbox?> { null }

private const val pageGap = 24f

/**
 * UIKit's projected end of a drag: where the finger's current velocity
 * would carry it under normal scroll deceleration (rate 0.998 per ms).
 */
private const val projection = 0.998f / (1 - 0.998f) / 1000f // seconds: ≈ 0.5

@Composable
fun ImageLightboxView(
    item: Lightbox.Item,
    dismiss: () -> Unit,
    /**
     * Annotate & Edit: mark the image up and send it to the AI to change.
     * Offered only where a chat can receive the result.
     */
    onEdit: (suspend (ImageAnnotation.Result) -> Unit)? = null,
    /** The annotator adds to a message being written rather than sending. */
    drafts: Boolean = false,
    /** Where the full pictures come from; the app's own connection unless given. */
    api: me.yetone.alma.networking.AlmaApi? = LocalApp.current?.api(me.yetone.alma.agents.LocalHerdrComputer.current),
) {
    val reduceMotion = LocalReduceMotion.current
    val context = LocalContext.current
    val density = LocalDensity.current
    val scope = rememberCoroutineScope()
    val urls = remember(item.id) { item.urls.ifEmpty { listOf(item.url) } }

    var annotating by remember { mutableStateOf(false) }
    var chromeHidden by remember { mutableStateOf(false) }
    val dragX = remember { Animatable(0f) }
    val dragY = remember { Animatable(0f) }
    var zoomed by remember { mutableStateOf(false) }
    var savedFlash by remember { mutableStateOf(false) }
    var saveError by remember { mutableStateOf<String?>(null) }
    var index by remember(item.id) { mutableIntStateOf(urls.indexOf(item.url).coerceAtLeast(0)) }
    val images = remember(item.id) { mutableStateMapOf(item.url to item.image) }
    // Pages whose image is the full-size one. The chat hands over the image
    // at its drawn size: the page shows that at once, then the picture as
    // sent, for zooming and saving.
    val full = remember(item.id) { mutableSetOf<String>() }
    /** How far the pages have moved under a sideways swipe. */
    val pageOffset = remember { Animatable(0f) }
    /** What the chrome's glass blurs: the pages. */
    val glass = remember { dev.chrisbanes.haze.HazeState() }
    var pageWidth by remember { mutableFloatStateOf(0f) }

    /** Pull distance (px) at which pull-down fade saturates; read in draw/layer phase. */
    val pullMaxPx = with(density) { 260.dp.toPx() }
    fun currentPullProgress(): Float = min(1f, abs(dragY.value) / pullMaxPx)
    val pullingChrome by remember(pullMaxPx) { derivedStateOf { min(1f, abs(dragY.value) / pullMaxPx) > 0.05f } }
    val current: Bitmap? = images[urls[index]]
    val gapPx = with(density) { pageGap.dp.toPx() }
    val bouncy: AnimationSpec<Float> = if (reduceMotion) tween(150) else Motion.bouncy()
    val pageSpec: AnimationSpec<Float> = if (reduceMotion) tween(150) else Motion.interactive()

    /** Follows the finger, with resistance past the first and last image. */
    fun pageDrag(dx: Float) {
        val edge = (dx > 0 && index == 0) || (dx < 0 && index == urls.size - 1)
        scope.launch(start = CoroutineStart.UNDISPATCHED) { pageOffset.snapTo(if (edge) dx * 0.3f else dx) }
    }

    /** A quarter of the way across, or a flick, turns the page. */
    fun pageEnd(dx: Float, projected: Float, velocityX: Float) {
        val width = max(pageWidth, 1f)
        var dir = 0
        if (dx < -width / 4 || projected < -width / 2) dir = 1
        if (dx > width / 4 || projected > width / 2) dir = -1
        if (dir == 0 || index + dir !in urls.indices) {
            scope.launch { pageOffset.animateTo(0f, bouncy, initialVelocity = velocityX) }
            return
        }
        Haptics.selection()
        scope.launch {
            pageOffset.animateTo(-dir * (width + gapPx), pageSpec, initialVelocity = velocityX)
            index += dir
            pageOffset.snapTo(0f)
        }
    }

    fun save(image: Bitmap) {
        scope.launch {
            val result = withContext(Dispatchers.IO) { saveToGallery(context, image) }
            if (result != null) {
                saveError = result
                Haptics.notify(Haptics.Notify.Error)
                return@launch
            }
            Haptics.notify(Haptics.Notify.Success)
            savedFlash = true
            delay(1600)
            savedFlash = false
        }
    }

    // `.statusBarHidden(chromeHidden)`; light glyphs on the black backdrop otherwise.
    val view = LocalView.current
    LaunchedEffect(chromeHidden) {
        val window = (view.parent as? DialogWindowProvider)?.window ?: return@LaunchedEffect
        val controller = WindowCompat.getInsetsController(window, view)
        controller.isAppearanceLightStatusBars = false
        if (chromeHidden) controller.hide(WindowInsetsCompat.Type.statusBars()) else controller.show(WindowInsetsCompat.Type.statusBars())
    }
    LaunchedEffect(Unit) { if (item.startAnnotating && onEdit != null) annotating = true }

    Box(Modifier.fillMaxSize()) {
        Box(
            Modifier.fillMaxSize()
                .drawBehind { drawRect(Color.Black.copy(alpha = 1f - currentPullProgress() * 0.85f)) }
                .clickable(remember { MutableInteractionSource() }, null) { chromeHidden = !chromeHidden },
        )

        AnimatedContent(
            annotating && onEdit != null && current != null,
            transitionSpec = { fadeIn(Motion.snappy()) togetherWith fadeOut(Motion.snappy()) },
            label = "annotate",
        ) { editing ->
            if (editing && onEdit != null && current != null) {
                ImageAnnotateView(current, onCancel = { annotating = false }, onApply = onEdit, drafting = drafts)
            } else {
                Box(Modifier.fillMaxSize()) {
                    // The open image with its neighbours on either side, a swipe away.
                    BoxWithConstraints(Modifier.fillMaxSize().hazeSource(glass)) {
                        val w = constraints.maxWidth.toFloat()
                        LaunchedEffect(w) { pageWidth = w }
                        val step = w + gapPx
                        val neighbours = (max(0, index - 1)..min(urls.size - 1, index + 1)).toList()
                        neighbours.forEach { i ->
                            androidx.compose.runtime.key(urls[i]) {
                                Box(Modifier.fillMaxSize().offset { IntOffset(((i - index) * step + pageOffset.value).roundToInt(), 0) }) {
                                    val image = images[urls[i]]
                                    if (image != null) {
                                        if (i == index) {
                                            ZoomableImage(
                                                image,
                                                zoomed = zoomed,
                                                onZoomed = { zoomed = it },
                                                onDrag = { x, y ->
                                                    scope.launch(start = CoroutineStart.UNDISPATCHED) { dragX.snapTo(x); dragY.snapTo(y) }
                                                },
                                                onDragReset = { vx, vy ->
                                                    scope.launch {
                                                        launch { dragX.animateTo(0f, bouncy, initialVelocity = vx * 0.4f) }
                                                        dragY.animateTo(0f, bouncy, initialVelocity = vy)
                                                    }
                                                },
                                                onPageDrag = if (urls.size > 1) ({ pageDrag(it) }) else null,
                                                onPageEnd = { dx, p, vx -> pageEnd(dx, p, vx) },
                                                dismiss = dismiss,
                                                modifier = Modifier.graphicsLayer {
                                                    val s = 1f - currentPullProgress() * 0.18f
                                                    scaleX = s
                                                    scaleY = s
                                                    translationX = dragX.value
                                                    translationY = dragY.value
                                                },
                                            )
                                        } else {
                                            val bmp = remember(image) { image.asImageBitmap() }
                                            Image(bmp, null, Modifier.fillMaxSize(), contentScale = ContentScale.Fit)
                                        }
                                    } else {
                                        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { Spinner(color = Color.White) }
                                    }
                                }
                                LaunchedEffect(urls[i]) {
                                    val u = urls[i]
                                    if (u in full) return@LaunchedEffect
                                    if (images[u] == null) ImageCache.cached(u, api?.scope)?.let { images[u] = it }
                                    val loaded = ImageCache.fullImage(u, api) ?: return@LaunchedEffect
                                    full += u
                                    images[u] = loaded
                                }
                            }
                        }
                    }

                    val chromeAlphaState = animateFloatAsState(
                        if (chromeHidden || zoomed || pullingChrome) 0f else 1f,
                        if (pullingChrome) tween(0) else Motion.snappy(),
                        label = "chrome",
                    )
                    val showChrome by remember { derivedStateOf { chromeAlphaState.value > 0f } }
                    if (showChrome) {
                        Chrome(
                            Modifier.graphicsLayer { alpha = chromeAlphaState.value },
                            glass = glass,
                            index = index,
                            count = urls.size,
                            canEdit = onEdit != null && current != null,
                            current = current,
                            savedFlash = savedFlash,
                            onClose = dismiss,
                            onEdit = {
                                Haptics.selection()
                                annotating = true
                            },
                            onShare = { img -> scope.launch { shareImage(context, img) } },
                            onSave = { img -> save(img) },
                        )
                    }
                }
            }
        }
    }

    saveError?.let { msg ->
        IosAlert("Couldn't save", msg, listOf(AlertButton("OK", AlertButton.Role.Cancel)), onDismiss = { saveError = null })
    }
}

@Composable
private fun Chrome(
    modifier: Modifier,
    glass: dev.chrisbanes.haze.HazeState,
    index: Int,
    count: Int,
    canEdit: Boolean,
    current: Bitmap?,
    savedFlash: Boolean,
    onClose: () -> Unit,
    onEdit: () -> Unit,
    onShare: (Bitmap) -> Unit,
    onSave: (Bitmap) -> Unit,
) {
    CompositionLocalProvider(LocalDark provides true) {
        Column(modifier.fillMaxSize()) {
            Box(Modifier.fillMaxWidth().statusBarsPadding().padding(horizontal = Theme.Spacing.gutter).padding(top = 4.dp)) {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    ChromeGlyph("xmark", "Close", glass, onClose)
                    Spacer(Modifier.weight(1f))
                    Row(horizontalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(8.dp)) {
                        if (canEdit) ChromeGlyph("pencil.and.outline", "Annotate and edit", glass, onEdit)
                        if (current != null) {
                            ChromeGlyph("square.and.arrow.up", "Share", glass) { onShare(current) }
                            AnimatedContent(
                                savedFlash,
                                transitionSpec = { fadeIn(Motion.snappy()) togetherWith fadeOut(Motion.snappy()) },
                                label = "save-glyph",
                            ) { flash ->
                                ChromeGlyph(if (flash) "checkmark" else "arrow.down.to.line", "Save", glass) { onSave(current) }
                            }
                        }
                    }
                }
                if (count > 1) {
                    AnimatedContent(
                        index,
                        transitionSpec = { fadeIn(Motion.snappy()) togetherWith fadeOut(Motion.snappy()) },
                        modifier = Modifier.align(Alignment.Center),
                        label = "page-count",
                    ) { i ->
                        Box(
                            Modifier.height(32.dp)
                                .backdropGlass(CircleShape, glass)
                                .padding(horizontal = 12.dp)
                                .semantics { contentDescription = "Image ${i + 1} of $count" },
                            contentAlignment = Alignment.Center,
                        ) {
                            T("${i + 1} / $count", IosFont.footnote.semibold.copy(fontFeatureSettings = "tnum"), Color.White)
                        }
                    }
                }
            }
            Spacer(Modifier.weight(1f))
        }
    }
}

@Composable
private fun ChromeGlyph(symbol: String, description: String, glass: dev.chrisbanes.haze.HazeState, action: () -> Unit) {
    Box(
        Modifier.size(40.dp)
            .backdropGlass(CircleShape, glass)
            .pressable(onClick = action)
            .semantics { contentDescription = description },
        contentAlignment = Alignment.Center,
    ) {
        Sym(symbol, IosFont.body.semibold, Color.White)
    }
}

/** Save to Photos: the picture goes into Pictures/Alma. Returns the error to show, or null. */
private fun saveToGallery(context: Context, image: Bitmap): String? {
    val values = ContentValues().apply {
        put(MediaStore.Images.Media.DISPLAY_NAME, "Alma-${System.currentTimeMillis()}.png")
        put(MediaStore.Images.Media.MIME_TYPE, "image/png")
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            put(MediaStore.Images.Media.RELATIVE_PATH, Environment.DIRECTORY_PICTURES + "/Alma")
            put(MediaStore.Images.Media.IS_PENDING, 1)
        }
    }
    val resolver = context.contentResolver
    val uri: Uri = try {
        resolver.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, values)
    } catch (_: SecurityException) {
        null
    } ?: return "Allow Alma to add photos in Settings to save images."
    return try {
        val ok = resolver.openOutputStream(uri)?.use { image.compress(Bitmap.CompressFormat.PNG, 100, it) } ?: false
        if (!ok) {
            resolver.delete(uri, null, null)
            return "This image couldn't be encoded."
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            resolver.update(uri, ContentValues().apply { put(MediaStore.Images.Media.IS_PENDING, 0) }, null, null)
        }
        null
    } catch (e: Exception) {
        runCatching { resolver.delete(uri, null, null) }
        e.localizedMessage ?: "This image couldn't be saved."
    }
}

/** `ShareLink(item: Image)`: the picture goes to the share sheet through the app's FileProvider. */
private suspend fun shareImage(context: Context, image: Bitmap) {
    val uri: Uri? = withContext(Dispatchers.IO) {
        try {
            val dir = File(context.cacheDir, "share").apply { mkdirs() }
            val file = File(dir, "Image.png")
            file.outputStream().use { image.compress(Bitmap.CompressFormat.PNG, 100, it) }
            androidx.core.content.FileProvider.getUriForFile(context, context.packageName + ".files", file)
        } catch (_: Exception) {
            null
        }
    }
    if (uri == null) return
    val send = Intent(Intent.ACTION_SEND).setType("image/png")
        .putExtra(Intent.EXTRA_STREAM, uri)
        .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
    runCatching { context.startActivity(Intent.createChooser(send, "Image").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
}

// MARK: - Zoom + pan + pull-to-dismiss

@Composable
private fun ZoomableImage(
    image: Bitmap,
    zoomed: Boolean,
    onZoomed: (Boolean) -> Unit,
    /** The pull-down offset, (dx × 0.4, dy) in pixels. */
    onDrag: (Float, Float) -> Unit,
    onDragReset: (Float, Float) -> Unit,
    /**
     * A sideways swipe at rest pages instead of pulling: its translation
     * while it moves, then its translation, projected end, and x velocity.
     */
    onPageDrag: ((Float) -> Unit)? = null,
    onPageEnd: ((Float, Float, Float) -> Unit)? = null,
    dismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val minScale = 1f
    val maxScale = 4f
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val scope = rememberCoroutineScope()

    val scale = remember { Animatable(1f) }
    var lastScale by remember { mutableFloatStateOf(1f) }
    val panX = remember { Animatable(0f) }
    val panY = remember { Animatable(0f) }
    var lastPan by remember { mutableStateOf(Offset.Zero) }
    val anchorX = remember { Animatable(0.5f) }
    val anchorY = remember { Animatable(0.5f) }
    var coords by remember { mutableStateOf<LayoutCoordinates?>(null) }

    BoxWithConstraints(modifier.fillMaxSize()) {
        val bw = constraints.maxWidth.toFloat()
        val bh = constraints.maxHeight.toFloat()
        val (fw, fh) = run {
            if (image.width <= 0 || image.height <= 0) return@run bw to bh
            val ratio = min(bw / image.width, bh / image.height)
            image.width * ratio to image.height * ratio
        }
        val origin = Offset((bw - fw) / 2, (bh - fh) / 2)
        val settle: AnimationSpec<Float> = Motion.settle()

        /** Keep the scaled image covering the viewport; never let it drift off into empty space. */
        fun clampedPan(p: Offset, s: Float): Offset {
            val scaledW = fw * s
            val scaledH = fh * s
            // The anchor shifts where the scaled image sits; account for it.
            val left = (bw - fw) / 2 - (anchorX.value * fw) * (s - 1)
            val top = (bh - fh) / 2 - (anchorY.value * fh) * (s - 1)
            val x = if (scaledW <= bw) (bw - scaledW) / 2 - left else p.x.coerceIn(bw - scaledW - left, -left)
            val y = if (scaledH <= bh) (bh - scaledH) / 2 - top else p.y.coerceIn(bh - scaledH - top, -top)
            return Offset(x, y)
        }

        fun anchorAt(location: Offset): Pair<Float, Float> =
            ((location.x - origin.x) / fw).coerceIn(0f, 1f) to ((location.y - origin.y) / fh).coerceIn(0f, 1f)

        fun animateAll(spec: AnimationSpec<Float>, s: Float, pan: Offset, anchor: Pair<Float, Float>? = null) {
            scope.launch { scale.animateTo(s, spec) }
            scope.launch { panX.animateTo(pan.x, spec) }
            scope.launch { panY.animateTo(pan.y, spec) }
            if (anchor != null) {
                scope.launch { anchorX.animateTo(anchor.first, spec) }
                scope.launch { anchorY.animateTo(anchor.second, spec) }
            }
        }

        Box(
            Modifier.fillMaxSize()
                .onGloballyPositioned { coords = it }
                .pointerInput(fw, fh) {
                    detectTapGestures(onDoubleTap = { location ->
                        Haptics.selection()
                        val spec: AnimationSpec<Float> = if (reduceMotion) tween(150) else settle
                        val s: Float
                        val pan = Offset.Zero
                        if (scale.value > 1) {
                            s = 1f
                            animateAll(spec, s, pan, 0.5f to 0.5f)
                        } else {
                            s = 2.5f
                            val a = anchorAt(location)
                            scope.launch { anchorX.snapTo(a.first); anchorY.snapTo(a.second) }
                            animateAll(spec, s, pan)
                        }
                        lastScale = s
                        lastPan = pan
                        onZoomed(s > 1)
                    })
                }
                .pointerInput(fw, fh, onPageDrag != null) {
                    val minDrag = 6.dp.toPx()
                    awaitEachGesture {
                        val down = awaitFirstDown(requireUnconsumed = false)
                        // Global space: the image itself moves and shrinks under the
                        // finger during a pull, so a local translation would chase
                        // its own offset and shake.
                        fun root(c: PointerInputChange): Offset = coords?.takeIf { it.isAttached }?.localToRoot(c.position) ?: c.position
                        val start = root(down)
                        val tracker = VelocityTracker()
                        tracker.addPosition(down.uptimeMillis, start)
                        var dragging = false
                        /** Whether the drag under way pages sideways, decided by its first move. */
                        var paging: Boolean? = null
                        var translation = Offset.Zero
                        var pinching = false
                        var pinchStartDistance = 0f
                        while (true) {
                            val event = awaitPointerEvent()
                            val pressed = event.changes.filter { it.pressed }
                            if (pressed.isEmpty()) break
                            if (pressed.size >= 2) {
                                // MagnifyGesture: two fingers zoom about where they first met.
                                val a = root(pressed[0])
                                val b = root(pressed[1])
                                val dist = (a - b).getDistance()
                                if (!pinching) {
                                    pinching = true
                                    pinchStartDistance = max(dist, 1f)
                                    if (lastScale == 1f && scale.value == 1f) {
                                        val center = (pressed[0].position + pressed[1].position) / 2f
                                        val an = anchorAt(center)
                                        scope.launch { anchorX.snapTo(an.first); anchorY.snapTo(an.second) }
                                    }
                                }
                                val magnification = dist / pinchStartDistance
                                val s = (lastScale * magnification).coerceIn(minScale * 0.7f, maxScale * 1.3f)
                                scope.launch(start = CoroutineStart.UNDISPATCHED) { scale.snapTo(s) }
                                onZoomed(s > 1.02f)
                                event.changes.forEach { if (it.positionChanged()) it.consume() }
                                continue
                            }
                            if (pinching) continue
                            val c = pressed.firstOrNull { it.id == down.id } ?: pressed[0]
                            val p = root(c)
                            tracker.addPosition(c.uptimeMillis, p)
                            translation = p - start
                            if (!dragging) {
                                if (translation.getDistance() < minDrag) continue
                                dragging = true
                            }
                            c.consume()
                            if (scale.value > 1) {
                                scope.launch(start = CoroutineStart.UNDISPATCHED) { panX.snapTo(lastPan.x + translation.x); panY.snapTo(lastPan.y + translation.y) }
                            } else {
                                val pages = paging ?: run {
                                    val sideways = onPageDrag != null && abs(translation.x) > abs(translation.y)
                                    paging = sideways
                                    sideways
                                }
                                if (pages && onPageDrag != null) {
                                    onPageDrag(translation.x)
                                } else {
                                    // Pull-down: the image follows the finger, the backdrop thins.
                                    onDrag(translation.x * 0.4f, translation.y)
                                }
                            }
                        }

                        if (pinching) {
                            // Magnify ended.
                            var s = scale.value.coerceIn(minScale, maxScale)
                            var pan = Offset(panX.value, panY.value)
                            var anchor: Pair<Float, Float>? = null
                            if (s <= 1.02f) {
                                s = 1f
                                pan = Offset.Zero
                                anchor = 0.5f to 0.5f
                            }
                            if (anchor == null) pan = clampedPan(pan, s)
                            animateAll(settle, s, pan, anchor)
                            lastScale = s
                            lastPan = pan
                            onZoomed(s > 1)
                            return@awaitEachGesture
                        }
                        if (!dragging) return@awaitEachGesture
                        val v = tracker.calculateVelocity()
                        val predicted = translation + Offset(v.x * projection, v.y * projection)
                        if (scale.value > 1) {
                            val pan = clampedPan(Offset(panX.value, panY.value), scale.value)
                            animateAll(settle, scale.value, pan)
                            lastPan = pan
                        } else if (paging == true) {
                            onPageEnd?.invoke(translation.x, predicted.x, v.x)
                        } else {
                            // Where the finger is heading matters more than where it is.
                            val dy = with(density) { translation.y.toDp().value }
                            val projected = with(density) { predicted.y.toDp().value }
                            if (abs(dy) > 120 || abs(projected) > 260) {
                                Haptics.impact(Haptics.Impact.Light)
                                dismiss()
                            } else {
                                onDragReset(v.x, v.y)
                            }
                        }
                    }
                },
            contentAlignment = Alignment.Center,
        ) {
            val imageBitmap = remember(image) { image.asImageBitmap() }
            Image(
                imageBitmap,
                contentDescription = "Image",
                contentScale = ContentScale.Fit,
                modifier = Modifier
                    .size(with(density) { fw.toDp() }, with(density) { fh.toDp() })
                    .graphicsLayer {
                        scaleX = scale.value
                        scaleY = scale.value
                        transformOrigin = TransformOrigin(anchorX.value, anchorY.value)
                        translationX = panX.value
                        translationY = panY.value
                    },
            )
        }
    }
}
