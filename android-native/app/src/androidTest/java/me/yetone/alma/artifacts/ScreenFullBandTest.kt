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

    private fun check(name: String, width: Int?, toggleKeys: Boolean = false) {
        val app = AppModel()
        val live = ScreenLiveModel(app)
        live.debugReceive(JsonValue.of("type" to "status", "bound" to true, "width" to 1512, "height" to 982, "windows" to true))
        live.debugFrame(androidx.compose.ui.graphics.ImageBitmap(1512, 982))
        rule.setContent {
            CompositionLocalProvider(LocalApp provides app) {
                Box(if (width != null) Modifier.width(width.dp).fillMaxHeight() else Modifier.fillMaxSize()) { ScreenFullView(live) {} }
            }
        }
        rule.waitForIdle()
        bands(name)
        if (toggleKeys) {
            // The keys bar shown, hidden, shown again: the picture fills
            // each room it is left, never the last one's.
            for (step in 1..2) {
                val label = if (rule.onAllNodes(androidx.compose.ui.test.hasContentDescription("Hide keys")).fetchSemanticsNodes().isNotEmpty()) "Hide keys" else "Show keys"
                rule.onNode(androidx.compose.ui.test.hasContentDescription(label)).performClick()
                rule.waitForIdle()
                bands("$name-$step-${if (label == "Hide keys") "nokeys" else "keys"}")
            }
        }
    }

    private fun bands(name: String) {
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("screen-bar-shots")!!
        val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
        File(dir, "band-$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }

        val bar = rule.onNodeWithTag("screen.topBar").fetchSemanticsNode().boundsInRoot
        val picture = rule.onNodeWithTag("screen.pictureArea").fetchSemanticsNode().boundsInRoot
        android.util.Log.i("Alma", "screen band test $name: bar $bar picture $picture")
        check(bar.bottom <= picture.top + 0.5f) { "$name: the top bar $bar over the picture $picture" }
        check(bar.top <= with(rule.density) { 70.dp.toPx() }) { "$name: the top bar $bar not at the top" }
        check(picture.height > 0f) { "$name: no room for the picture $picture" }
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
            val nodes = rule.onAllNodes(androidx.compose.ui.test.hasContentDescription(label)).fetchSemanticsNodes()
            for (n in nodes) {
                val b = n.boundsInRoot
                check(b.height >= with(rule.density) { 29.dp.toPx() }) { "$name: $label squeezed $b" }
                check(b.bottom <= bar.bottom + 0.5f && b.top >= bar.top - 0.5f) { "$name: $label $b out of the bar $bar" }
            }
        }
    }

    @Test fun barAbovePictureNarrow() = check("narrow", 340)
    @Test fun barAbovePictureWhole() = check("whole", null)
    @Test fun pictureFillsWithKeysShownAndHidden() = check("keys", null, toggleKeys = true)
}
