package me.yetone.alma.artifacts

import android.graphics.Bitmap
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onRoot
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

/** fengweilin, 2026-11-25: upright in full screen, a long status pushed the
 *  buttons on the bar's right out of sight. Every one stays inside a narrow
 *  phone's width. */
@RunWith(AndroidJUnit4::class)
class ScreenFullBarTest {
    @get:Rule val rule = createComposeRule()

    @Test fun buttonsStayOnScreenUpright() {
        val app = AppModel()
        val live = ScreenLiveModel(app)
        live.debugReceive(
            JsonValue.of(
                "type" to "status", "bound" to false, "width" to 1512, "height" to 982, "windows" to true,
                "error" to "Screen recording permission is needed on the computer. Open System Settings to allow it.",
            ),
        )
        rule.setContent {
            CompositionLocalProvider(LocalApp provides app) {
                Box(Modifier.width(340.dp).fillMaxHeight()) { ScreenFullView(live) {} }
            }
        }
        rule.waitForIdle()
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("screen-bar-shots")!!
        val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
        File(dir, "bar-upright.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }

        val width = with(rule.density) { 340.dp.toPx() }
        // Either label: the emulator may be lying sideways.
        val either = setOf("Show keys", "Hide keys", "Turn sideways", "Turn upright")
        for (label in listOf("Close", "Turn sideways", "Turn upright", "Dictate", "Show keys", "Hide keys")) {
            val nodes = rule.onAllNodes(androidx.compose.ui.test.hasContentDescription(label)).fetchSemanticsNodes()
            if (label in either && nodes.isEmpty()) continue
            check(nodes.isNotEmpty()) { "$label missing" }
            val b = nodes.first().boundsInRoot
            check(b.width >= with(rule.density) { 29.dp.toPx() } && b.right <= width + 0.5f) { "$label squeezed or off screen: $b (width $width)" }
        }
        val keys = rule.onAllNodes(androidx.compose.ui.test.hasContentDescription("Show keys")).fetchSemanticsNodes() +
            rule.onAllNodes(androidx.compose.ui.test.hasContentDescription("Hide keys")).fetchSemanticsNodes()
        check(keys.isNotEmpty()) { "keys button missing" }
        val turn = rule.onAllNodes(androidx.compose.ui.test.hasContentDescription("Turn sideways")).fetchSemanticsNodes() +
            rule.onAllNodes(androidx.compose.ui.test.hasContentDescription("Turn upright")).fetchSemanticsNodes()
        check(turn.isNotEmpty()) { "rotate button missing" }
        rule.onNodeWithContentDescription("Controlling the entire screen. Choose what to control").assertExists()
    }
}
