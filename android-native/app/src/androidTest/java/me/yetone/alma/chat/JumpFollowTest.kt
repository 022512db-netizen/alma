package me.yetone.alma.chat

import android.accessibilityservice.AccessibilityServiceInfo
import android.app.UiAutomation
import android.graphics.Rect
import android.os.SystemClock
import android.view.InputDevice
import android.view.MotionEvent
import android.view.accessibility.AccessibilityNodeInfo
import androidx.activity.compose.setContent
import androidx.compose.runtime.CompositionLocalProvider
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AlmaActivity
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.ProvideGlass
import me.yetone.alma.networking.ThreadEvent
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.time.Instant

/**
 * A reader who scrolls up while a reply streams and taps the arrow to
 * follow it again stays at the end as the reply keeps growing. On Android
 * 8.69 the next lines that came in threw the page back up to the message
 * that was sent, and the arrow had to be tapped again (Discord: tangcuyu).
 */
@RunWith(AndroidJUnit4::class)
class JumpFollowTest {
    private val instrumentation get() = InstrumentationRegistry.getInstrumentation()
    private val automation by lazy {
        instrumentation.getUiAutomation(UiAutomation.FLAG_DONT_SUPPRESS_ACCESSIBILITY_SERVICES).also { a ->
            a.serviceInfo = a.serviceInfo.apply { flags = flags or AccessibilityServiceInfo.FLAG_RETRIEVE_INTERACTIVE_WINDOWS }
        }
    }
    private val height get() = instrumentation.targetContext.resources.displayMetrics.heightPixels.toFloat()
    private val width get() = instrumentation.targetContext.resources.displayMetrics.widthPixels.toFloat()

    private fun added(id: String, role: String, text: String, at: Instant, state: String = "done") = ThreadEvent.local(
        "message_added",
        JsonValue.parse(
            """{"id":"$id","threadId":"jump","createdAt":"$at","metadata":{},
               "message":{"role":"$role","parts":[{"type":"text","text":${JsonValue.Str(text).text},"state":"$state"}]}}""",
        )!!,
    )

    private fun delta(id: String, seq: Int, text: String) = ThreadEvent.local(
        "message_delta",
        JsonValue.parse(
            """{"messageId":"$id","deltas":[{"type":"text_append","seq":$seq,"partIndex":0,"text":${JsonValue.Str(text).text}}]}""",
        )!!,
    )

    private fun generating(on: Boolean) = ThreadEvent.local("thread_generating", JsonValue.parse("""{"isGenerating":$on}""")!!)

    private fun line(i: Int) = "\n\nLine $i of the reply: the build log goes on, 编译继续输出更多内容，一行接一行地往下长。"

    /** The page as a phone that sent the question shows it ([sent]), or one that only watches. */
    private fun followsAfterTheArrow(sent: Boolean) {
        val app = AppModel()
        val model = ThreadModel.draft("jump", null, app, lazy = true)
        val t0 = Instant.now().minusSeconds(10_000)
        for (i in 0 until 6) {
            model.handle(added("u$i", "user", "Question $i", t0.plusSeconds(i * 120L)))
            model.handle(added("a$i", "assistant", (0 until 12).joinToString("") { line(it) }, t0.plusSeconds(i * 120L + 60)))
        }
        model.handle(generating(false))
        ActivityScenario.launch(AlmaActivity::class.java).use { scenario ->
            scenario.onActivity { a ->
                a.setContent { CompositionLocalProvider(LocalApp provides app) { ProvideGlass { ChatView(app, model) } } }
            }
            waitUntil(30_000, "the conversation") { bounds("Question 5") != null }
            Thread.sleep(1500)
            val main = { f: () -> Unit -> instrumentation.runOnMainSync(f) }
            main {
                model.handle(added("u6", "user", "The question that was sent", Instant.now()))
                // What a send from this phone does to the page (ThreadModel.send).
                if (sent) {
                    val f = ThreadModel::class.java.getDeclaredField("sendTick\$delegate").apply { isAccessible = true }
                    val s = f.get(model) as androidx.compose.runtime.MutableIntState
                    s.intValue += 1
                }
                model.handle(generating(true))
                model.handle(added("a6", "assistant", "Starting.", Instant.now(), state = "streaming"))
            }
            var seq = 0
            fun stream(n: Int, gapMs: Long = 120) = repeat(n) {
                seq += 1
                val s = seq
                main { model.handle(delta("a6", s, line(s))) }
                Thread.sleep(gapMs)
            }
            // A reply longer than the screen.
            stream(40)
            // Followed all the way: the end is on screen, not the question.
            val before = bounds("The question that was sent")
            assertTrue("sent=$sent: the stream left the page on the question at ${before?.top}", before == null || before.bottom <= 0 || before.top >= height)
            // The reader goes back up to read.
            repeat(3) { fling(height * 0.3f, height * 0.8f); Thread.sleep(500) }
            stream(10)
            val arrow = waitFor(5_000, "the follow arrow") { described("Follow live reply") }
            tap(arrow.exactCenterX(), arrow.exactCenterY())
            Thread.sleep(800)
            // Every moment after the arrow: the arrow stays gone (the reader is
            // at the end), and the sent question is not what's on screen.
            val misses = mutableListOf<String>()
            repeat(40) { i ->
                stream(1, 150)
                if (described("Follow live reply") != null) misses += "arrow back after line ${seq}"
                val q = bounds("The question that was sent")
                if (q != null && q.top > 0 && q.bottom < height) misses += "question on screen after line ${seq} at ${q.top}"
            }
            main { model.handle(generating(false)) }
            assertTrue("sent=$sent: ${misses.take(6)} (${misses.size} in all)", misses.isEmpty())
        }
    }

    @Test fun watchingFollowsAfterTheArrow() = followsAfterTheArrow(sent = false)

    @Test fun sentFollowsAfterTheArrow() = followsAfterTheArrow(sent = true)

    // MARK: the screen

    private fun waitUntil(ms: Long, what: String, cond: () -> Boolean) {
        val end = SystemClock.uptimeMillis() + ms
        while (!cond()) {
            if (SystemClock.uptimeMillis() > end) throw AssertionError("timed out: $what")
            Thread.sleep(50)
        }
    }

    private fun <T> waitFor(ms: Long, what: String, get: () -> T?): T {
        var v: T? = null
        waitUntil(ms, what) { v = get(); v != null }
        return v!!
    }

    private fun find(match: (AccessibilityNodeInfo) -> Boolean): Rect? {
        fun walk(n: AccessibilityNodeInfo?, depth: Int): Rect? {
            if (n == null || depth > 50) return null
            if (match(n)) {
                val r = Rect()
                n.getBoundsInScreen(r)
                if (r.height() > 1) return r
            }
            for (c in 0 until n.childCount) walk(n.getChild(c), depth + 1)?.let { return it }
            return null
        }
        if (android.os.Build.VERSION.SDK_INT >= 34) automation.clearCache()
        return automation.windows.firstNotNullOfOrNull { walk(it.root, 0) }
    }

    private fun bounds(t: String): Rect? = find { it.text?.toString()?.contains(t) == true }

    private fun described(d: String): Rect? = find { it.contentDescription?.toString() == d }

    private fun inject(action: Int, down: Long, x: Float, y: Float) {
        val ev = MotionEvent.obtain(down, SystemClock.uptimeMillis(), action, x, y, 0)
        ev.source = InputDevice.SOURCE_TOUCHSCREEN
        automation.injectInputEvent(ev, true)
        ev.recycle()
    }

    private fun tap(x: Float, y: Float) {
        val down = SystemClock.uptimeMillis()
        inject(MotionEvent.ACTION_DOWN, down, x, y)
        Thread.sleep(40)
        inject(MotionEvent.ACTION_UP, down, x, y)
    }

    private fun fling(fromY: Float, toY: Float) {
        val x = width * 0.5f
        val down = SystemClock.uptimeMillis()
        inject(MotionEvent.ACTION_DOWN, down, x, fromY)
        val steps = 10
        for (s in 1..steps) {
            Thread.sleep(12)
            inject(MotionEvent.ACTION_MOVE, down, x, fromY + (toY - fromY) * s / steps)
        }
        inject(MotionEvent.ACTION_UP, down, x, toY)
    }
}
