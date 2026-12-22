package me.yetone.alma.design

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.graphics.toPixelMap
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.Dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * A NavStack in a split view's page column keeps its slides inside the
 * column. Unclipped, the page under a sliding one (shifted a third of the
 * column to the left) was drawn over the list beside it while Back played
 * on an unfolded Galaxy Z Fold 7 (X: @jimlee0824v2). Laid out at the Fold's
 * near-square unfolded shape (2184×1968, ~1.11:1), the list 40% of it as
 * ThreadsView's SplitHome makes it under 820dp.
 */
@RunWith(AndroidJUnit4::class)
class NavStackSplitClipTest {
    @get:Rule val rule = createComposeRule()

    private val sidebar = Color(0xFFFF0000)

    @Test fun foldSplitPushAndPopStayInTheColumn() {
        val path = NavPath()
        var listWidth = Dp.Unspecified
        rule.mainClock.autoAdvance = false
        rule.setContent {
            BoxWithConstraints(Modifier.fillMaxSize()) {
                // The Fold's inner screen, landscape, as large as fits.
                val w = minOf(maxWidth, maxHeight * (2184f / 1968f))
                val h = w * (1968f / 2184f)
                listWidth = w * 0.4f
                Row(Modifier.size(w, h).testTag("split")) {
                    Box(Modifier.width(listWidth).fillMaxHeight().background(sidebar))
                    Box(Modifier.weight(1f).fillMaxHeight()) {
                        NavStack(
                            path, background = Color(0xFF0000FF),
                            root = { Box(Modifier.fillMaxSize().background(Color(0xFF00FF00))) },
                        ) { Box(Modifier.fillMaxSize().background(Color(0xFFFFFF00))) }
                    }
                }
            }
        }
        rule.waitForIdle()
        assertSidebarClean("at rest")

        rule.runOnIdle { path.push("agent") }
        frames(6)
        assertSidebarClean("mid push")
        frames(120)
        assertSidebarClean("pushed")

        rule.runOnIdle { path.pop() }
        frames(4)
        assertSidebarClean("mid pop")
        frames(120)
        assertSidebarClean("popped")
    }

    private fun frames(n: Int) = repeat(n) {
        rule.mainClock.advanceTimeByFrame()
        rule.waitForIdle()
    }

    /** Every pixel of the list's column is still the list's colour. */
    private fun assertSidebarClean(stage: String) {
        val shot = rule.onNodeWithTag("split").captureToImage()
        val dir = androidx.test.platform.app.InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("navstack-split")!!
        java.io.File(dir, "${stage.replace(' ', '-')}.png").outputStream().use {
            shot.asAndroidBitmap().compress(android.graphics.Bitmap.CompressFormat.PNG, 100, it)
        }
        val image = shot.toPixelMap()
        // The list is the left 40%; leave a pixel for antialiasing at its edge.
        val right = (image.width * 0.4f).toInt() - 2
        var bad = 0
        var firstBad = ""
        for (y in 0 until image.height step 8) for (x in 0 until right step 4) {
            if (image[x, y].toArgb() != sidebar.toArgb()) {
                if (bad == 0) firstBad = "($x,$y)=${Integer.toHexString(image[x, y].toArgb())}"
                bad++
            }
        }
        android.util.Log.i("NavStackSplitClip", "$stage: ${image.width}x${image.height}, $bad foreign pixels in the list")
        assertTrue("$stage: the page column drew over the list at $bad samples, first $firstBad", bad == 0)
    }
}
