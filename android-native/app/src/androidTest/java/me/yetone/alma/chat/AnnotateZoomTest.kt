package me.yetone.alma.chat

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.pinch
import androidx.compose.ui.test.swipe
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.design.ProvideGlass
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/**
 * Annotate & Edit zooms: two fingers pinch the picture in, the pinch leaves
 * no mark, one finger still draws on the zoomed picture, and pinching back
 * out settles at the fitted size. Shots land in the app's external files
 * dir under annotate-zoom/.
 */
@RunWith(AndroidJUnit4::class)
class AnnotateZoomTest {
    @get:Rule val rule = createComposeRule()

    private val dir: File
        get() = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("annotate-zoom")!!

    private fun card(): Bitmap {
        val b = Bitmap.createBitmap(1200, 1600, Bitmap.Config.ARGB_8888)
        val c = Canvas(b)
        c.drawColor(0xFFEDEDED.toInt())
        val line = Paint().apply { color = 0xFFBFBFBF.toInt(); strokeWidth = 2f }
        for (x in 0..1200 step 100) c.drawLine(x.toFloat(), 0f, x.toFloat(), 1600f, line)
        for (y in 0..1600 step 100) c.drawLine(0f, y.toFloat(), 1200f, y.toFloat(), line)
        val fills = listOf(0xFF30B0C7, 0xFFFF9500, 0xFF5856D6, 0xFFFF2D55)
        fills.forEachIndexed { i, f ->
            val l = 120f + (i % 2) * 520f
            val t = 160f + (i / 2) * 640f
            c.drawRoundRect(l, t, l + 440f, t + 520f, 40f, 40f, Paint().apply { color = f.toInt() })
        }
        c.drawText("fine print 12 px: the spot to mark", 540f, 800f, Paint().apply { color = 0xFF000000.toInt(); textSize = 12f })
        return b
    }

    private fun shot(name: String) {
        rule.waitForIdle()
        dir.mkdirs()
        File(dir, "$name.png").outputStream().use { rule.onRoot().captureToImage().asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    @Test
    fun pinchZoomsAndOneFingerStillDraws() {
        rule.setContent { ProvideGlass { ImageAnnotateView(card(), onCancel = {}, onApply = {}) } }
        rule.waitForIdle()
        shot("1-fitted")

        rule.onRoot().performTouchInput {
            pinch(center - Offset(40f, 0f), center - Offset(360f, 0f), center + Offset(40f, 0f), center + Offset(360f, 0f), durationMillis = 400)
        }
        rule.mainClock.advanceTimeBy(800)
        shot("2-zoomed")
        // A pinch is not a stroke: no mark, so the hint is still there.
        rule.onNodeWithText("Draw on the spots to change").assertExists()
        assertEquals("the pinch drew a mark", 0, rule.onAllNodesWithText("Add a note").fetchSemanticsNodes().size)

        rule.onRoot().performTouchInput { swipe(center - Offset(200f, 120f), center + Offset(200f, 120f), 300) }
        rule.mainClock.advanceTimeBy(800)
        shot("3-drawn-zoomed")
        assertTrue("one finger no longer draws when zoomed", rule.onAllNodesWithText("Add a note").fetchSemanticsNodes().isNotEmpty())

        rule.onRoot().performTouchInput {
            pinch(center - Offset(360f, 0f), center - Offset(40f, 0f), center + Offset(360f, 0f), center + Offset(40f, 0f), durationMillis = 400)
        }
        rule.mainClock.advanceTimeBy(800)
        shot("4-back-to-fit")
    }
}
