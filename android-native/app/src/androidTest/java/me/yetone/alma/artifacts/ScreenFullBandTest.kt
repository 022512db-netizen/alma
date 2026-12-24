package me.yetone.alma.artifacts

import android.graphics.Bitmap
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.support.JsonValue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** The full-screen page's two bands, as on iOS (ScreenTopBandUITests): the
 *  top bar at the top, the picture from its bottom edge down, never under
 *  it. Floating over the picture, the bar sat right over the Mac's menu bar
 *  and Chrome's tabs (iOS photo, a Duo half folded, 2026-11-29 21:45). */
@RunWith(AndroidJUnit4::class)
class ScreenFullBandTest {
    @get:Rule val rule = createComposeRule()

    private fun check(name: String, width: Int?, toggleKeys: Boolean = false, tabletop: Boolean = false) {
        val app = AppModel()
        val live = ScreenLiveModel(app)
        live.debugReceive(JsonValue.of("type" to "status", "bound" to true, "width" to 1512, "height" to 982, "windows" to true))
        live.debugFrame(androidx.compose.ui.graphics.ImageBitmap(1512, 982))
        rule.setContent {
            CompositionLocalProvider(LocalApp provides app) {
                // Propped half open: a fold across the window's middle.
                val window = androidx.compose.ui.platform.LocalWindowInfo.current.containerSize
                val fold = if (tabletop) me.yetone.alma.support.Fold(
                    androidx.compose.ui.geometry.Rect(0f, window.height / 2f, window.width.toFloat(), window.height / 2f),
                    vertical = false, halfOpened = true, separating = true,
                ) else null
                CompositionLocalProvider(me.yetone.alma.support.LocalFold provides fold) {
                    Box(if (width != null) Modifier.width(width.dp).fillMaxHeight() else Modifier.fillMaxSize()) { ScreenFullView(live) {} }
                }
            }
        }
        rule.waitForIdle()
        bands(name)
        if (tabletop) lidBar(name)
        if (toggleKeys) {
            // The keys bar shown, hidden, shown again: the picture fills
            // each room it is left, never the last one's.
            for (step in 1..2) {
                // Flat, the toggle is in the bar behind its handle.
                live.fullBarShown = true
                rule.waitForIdle()
                val label = if (rule.onAllNodes(androidx.compose.ui.test.hasContentDescription("Hide keys")).fetchSemanticsNodes().isNotEmpty()) "Hide keys" else "Show keys"
                // (with the keys up, the keys bar has a Hide keys of its own)
                rule.onAllNodes(androidx.compose.ui.test.hasContentDescription(label))[0].performClick()
                rule.waitForIdle()
                bands("$name-$step-${if (label == "Hide keys") "nokeys" else "keys"}")
            }
        }
    }

    private fun bands(name: String) {
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("screen-bar-shots")!!
        val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
        File(dir, "band-$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }

        // Flat, the page is all picture: no band of buttons, the bar waits
        // behind its handle (9dd570ec1). Held half open, the bar keeps its band.
        val bars = rule.onAllNodes(androidx.compose.ui.test.hasTestTag("screen.topBar")).fetchSemanticsNodes()
        val picture = rule.onNodeWithTag("screen.pictureArea").fetchSemanticsNode().boundsInRoot
        check(picture.height > 0f) { "$name: no room for the picture $picture" }
        val bar = if (bars.isEmpty()) {
            rule.onNodeWithTag("screen.controlsHandle").assertExists()
            check(picture.top <= with(rule.density) { 70.dp.toPx() }) { "$name: a band $picture above the picture" }
            androidx.compose.ui.geometry.Rect(0f, 0f, picture.right, picture.top)
        } else {
            val bar = bars.first().boundsInRoot
            android.util.Log.i("Alma", "screen band test $name: bar $bar picture $picture")
            check(bar.bottom <= picture.top + 0.5f) { "$name: the top bar $bar over the picture $picture" }
            check(bar.top <= with(rule.density) { 70.dp.toPx() }) { "$name: the top bar $bar not at the top" }
            bar
        }
        // The picture fills the room the bars leave: one side edge to edge,
        // the black on the other even (iOS: ScreenFill).
        val room = rule.onNodeWithTag("screen.room", useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        val shown = rule.onNodeWithTag("screen.stage", useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        val px = with(rule.density) { 1.dp.toPx() }
        android.util.Log.i("Alma", "screen band test $name: room $room picture $shown")
        check(room.top >= bar.bottom - 0.5f) { "$name: the room $room under the top bar $bar" }
        check(kotlin.math.abs(shown.width - room.width) <= px || kotlin.math.abs(shown.height - room.height) <= px) { "$name: the picture $shown fills neither side of $room" }
        check(kotlin.math.abs((shown.left - room.left) - (room.right - shown.right)) <= px) { "$name: uneven sides, $shown in $room" }
        check(kotlin.math.abs((shown.top - room.top) - (room.bottom - shown.bottom)) <= px) { "$name: uneven ends, $shown in $room" }
        for (label in listOf("Close", "Show keys", "Hide keys")) {
            if (bars.isEmpty()) break
            val nodes = rule.onAllNodes(androidx.compose.ui.test.hasContentDescription(label)).fetchSemanticsNodes()
            for (n in nodes) {
                val b = n.boundsInRoot
                check(b.height >= with(rule.density) { 29.dp.toPx() }) { "$name: $label squeezed $b" }
                check(b.bottom <= bar.bottom + 0.5f && b.top >= bar.top - 0.5f) { "$name: $label $b out of the bar $bar" }
            }
        }
    }

    /** Tabletop with the keys out, the bar is the lid's top band, as on iOS
     *  (ScreenLidBarUITests): close and the status at the left, the
     *  toggles at the right, 44 or more tall, every one inside it, none on
     *  the deck (photo, a Duo half folded, 2026-11-30 15:25). */
    private fun lidBar(name: String) {
        val bar = rule.onNodeWithTag("screen.topBar").fetchSemanticsNode().boundsInRoot
        val picture = rule.onNodeWithTag("screen.pictureArea").fetchSemanticsNode().boundsInRoot
        val status = rule.onNodeWithTag("screen.status", useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        val node = { label: String -> rule.onNode(androidx.compose.ui.test.hasContentDescription(label)).fetchSemanticsNode().boundsInRoot }
        // (the mouse mode is the deck's, ea7663ac9)
        val close = node("Close"); val keys = node("Hide keys")
        val dp = { px: Float -> with(rule.density) { px.toDp().value } }
        android.util.Log.i("Alma", "screen lid bar test $name: bar $bar (${dp(bar.height)}dp) picture $picture close $close status $status keys $keys")
        check(dp(bar.bottom - bar.top) >= 43.5f) { "$name: a band ${dp(bar.height)}dp tall" }
        check(bar.bottom <= picture.top + 0.5f) { "$name: the bar $bar over the picture $picture" }
        for ((label, b) in listOf("Close" to close, "status" to status, "keys" to keys)) {
            check(b.top >= bar.top - 0.5f && b.bottom <= bar.bottom + 0.5f && b.left >= bar.left - 0.5f && b.right <= bar.right + 0.5f) { "$name: $label $b out of the bar $bar" }
            check(b.bottom <= picture.top + 0.5f) { "$name: $label $b on the picture or the deck" }
        }
        check(status.left < bar.center.x && status.left - close.right <= with(rule.density) { 12.dp.toPx() }) { "$name: the status $status not beside Close $close" }
        check(keys.left > bar.center.x) { "$name: the keys toggle $keys not at the right" }
    }

    @Test fun tabletopBarIsTheLidsBand() = check("tabletop", null, tabletop = true)
    @Test fun barAbovePictureNarrow() = check("narrow", 340)
    @Test fun barAbovePictureWhole() = check("whole", null)
    @Test fun pictureFillsWithKeysShownAndHidden() = check("keys", null, toggleKeys = true)
}
