// Where a foldable's fold runs across the window, for the pages that lay
// themselves out around it. iOS has one foldable, the iPhone Duo, and
// hands its fold to UIKit's own containers (ThreadsView's DuoHome); on
// Android Jetpack WindowManager reports the hinge as a FoldingFeature, and
// the pages place their halves either side of it:
//
// - book (a vertical fold, the device open like a book): the chats list on
//   the left panel, the open chat on the right, never across the crease;
// - tabletop (a horizontal fold, half open, propped on a desk): the
//   computer's screen on the upper half, its keyboard and buttons on the
//   lower one, like a laptop.
//
// ALMA_DEV_FOLD=book|tabletop stands a fold in on an emulator with none:
// a 0dp crease down the middle of the window, half open.

package me.yetone.alma.support

import android.app.Activity
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.window.layout.FoldingFeature
import androidx.window.layout.WindowInfoTracker

/** A fold across the window, in window pixels. */
data class Fold(
    /** The crease (zero width on a seamless display, the hinge's on a dual-screen one). */
    val bounds: Rect,
    /** Runs top to bottom: the book posture, panels left and right. */
    val vertical: Boolean,
    /** Half open, neither flat nor shut: the tabletop and book postures. */
    val halfOpened: Boolean,
    /** The two sides are separate places to put things: half open, or a
     *  hinge that hides what is under it. A flat seamless fold is not. */
    val separating: Boolean,
) {
    /** Propped on a desk: the fold across, half open. */
    val tabletop: Boolean get() = !vertical && halfOpened
    /** Open like a book: a fold down the middle that splits the window. */
    val book: Boolean get() = vertical && separating
}

/** The window's fold, or null (no foldable, or folded shut). */
val LocalFold = compositionLocalOf<Fold?> { null }

/** Follows the activity's window layout for a fold. */
@Composable
fun rememberFold(activity: Activity): Fold? {
    var fold by remember { mutableStateOf<Fold?>(null) }
    val dev = remember { DevFlags.env("ALMA_DEV_FOLD") }
    if (dev != null) {
        val size = LocalWindowInfo.current.containerSize
        return remember(dev, size) {
            val book = dev == "book"
            val mid = if (book) size.width / 2f else size.height / 2f
            Fold(
                bounds = if (book) Rect(mid, 0f, mid, size.height.toFloat()) else Rect(0f, mid, size.width.toFloat(), mid),
                vertical = book, halfOpened = true, separating = true,
            )
        }
    }
    LaunchedEffect(activity) {
        WindowInfoTracker.getOrCreate(activity).windowLayoutInfo(activity).collect { info ->
            val f = info.displayFeatures.filterIsInstance<FoldingFeature>().firstOrNull()
            fold = f?.let {
                val b = it.bounds
                Fold(
                    bounds = Rect(b.left.toFloat(), b.top.toFloat(), b.right.toFloat(), b.bottom.toFloat()),
                    vertical = it.orientation == FoldingFeature.Orientation.VERTICAL,
                    halfOpened = it.state == FoldingFeature.State.HALF_OPENED,
                    separating = it.isSeparating,
                )
            }
        }
    }
    return fold
}
