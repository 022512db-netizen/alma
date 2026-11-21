package me.yetone.alma.artifacts

import android.os.SystemClock
import android.view.MotionEvent
import android.webkit.WebView
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.viewinterop.AndroidView
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.design.IosSheet
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * A generated page opened from the workspace sheet must scroll under the
 * finger. The sheet's drag took the gesture and the page stayed put
 * (Discord, Lifesign: "通过面板打开会发现无法下拉滚动").
 */
@RunWith(AndroidJUnit4::class)
class HtmlSheetScrollTest {
    @get:Rule val rule = createComposeRule()

    private val page = "<!doctype html><html><head><meta name=viewport content='width=device-width,initial-scale=1'></head><body>" +
        (1..200).joinToString("") { "<p style='font-size:20px'>row $it</p>" } + "</body></html>"

    private fun swipeUp(web: WebView) {
        val loc = IntArray(2)
        rule.runOnIdle { web.getLocationOnScreen(loc) }
        val x = loc[0] + web.width / 2f
        val y0 = loc[1] + web.height * 0.75f
        val y1 = loc[1] + web.height * 0.25f
        val inst = InstrumentationRegistry.getInstrumentation()
        val down = SystemClock.uptimeMillis()
        fun send(action: Int, t: Long, y: Float) {
            val e = MotionEvent.obtain(down, t, action, x, y, 0)
            e.source = android.view.InputDevice.SOURCE_TOUCHSCREEN
            inst.uiAutomation.injectInputEvent(e, true)
            e.recycle()
        }
        send(MotionEvent.ACTION_DOWN, down, y0)
        val steps = 20
        for (i in 1..steps) {
            SystemClock.sleep(16)
            send(MotionEvent.ACTION_MOVE, down + i * 16L, y0 + (y1 - y0) * i / steps)
        }
        send(MotionEvent.ACTION_UP, down + (steps + 1) * 16L, y1)
    }

    @Test fun aPageInTheSheetScrollsUnderTheFinger() {
        var web: WebView? = null
        rule.setContent {
            IosSheet(onDismiss = {}, grabber = false, page = true) {
                AndroidView(
                    modifier = Modifier.fillMaxSize(),
                    factory = { ctx ->
                        WebView(ctx).apply {
                            HtmlPreview.keepDrags(this)
                            loadDataWithBaseURL(null, page, "text/html", "utf-8", null)
                            web = this
                        }
                    },
                )
            }
        }
        rule.waitUntil(20_000) { rule.runOnIdle { (web?.contentHeight ?: 0) > 1000 && web!!.isAttachedToWindow } }
        SystemClock.sleep(800) // the sheet's entrance settles
        swipeUp(web!!)
        rule.waitUntil(5_000) { rule.runOnIdle { web!!.scrollY > 0 } }
        assertTrue(rule.runOnIdle { web!!.scrollY } > 0)
    }
}
