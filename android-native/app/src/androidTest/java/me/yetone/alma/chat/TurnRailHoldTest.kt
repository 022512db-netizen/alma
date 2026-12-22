package me.yetone.alma.chat

import android.accessibilityservice.AccessibilityServiceInfo
import android.app.UiAutomation
import android.graphics.Rect
import android.os.SystemClock
import android.view.InputDevice
import android.view.KeyEvent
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
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.time.Instant

/**
 * The turn rail of a long chat: where its strip is with the keyboard down
 * and up, and a hold on it bringing up the card of the message under the
 * finger and jumping there on lifting. Printed as `RAIL …` lines, with
 * screenshots in /data/local/tmp/rail-<label>/.
 */
@RunWith(AndroidJUnit4::class)
class TurnRailHoldTest {
    private val turns = 30
    private val instrumentation get() = InstrumentationRegistry.getInstrumentation()
    private val automation by lazy {
        instrumentation.getUiAutomation(UiAutomation.FLAG_DONT_SUPPRESS_ACCESSIBILITY_SERVICES).also { a ->
            a.serviceInfo = a.serviceInfo.apply { flags = flags or AccessibilityServiceInfo.FLAG_RETRIEVE_INTERACTIVE_WINDOWS }
        }
    }

    private fun message(id: String, role: String, text: String, at: Instant) = ThreadEvent.local(
        "message_added",
        JsonValue.parse(
            """{"id":"$id","threadId":"rail","createdAt":"$at","metadata":{},
               "message":{"role":"$role","parts":[{"type":"text","text":${JsonValue.Str(text).text},"state":"done"}]}}""",
        )!!,
    )

    @Test fun holdPicksAndJumps() {
        val app = AppModel()
        val model = ThreadModel.draft("rail", null, app, lazy = true)
        val t0 = Instant.now().minusSeconds(10_000)
        for (i in 0 until turns) {
            model.handle(message("u$i", "user", "Question $i about the archive", t0.plusSeconds(i * 120L)))
            model.handle(message("a$i", "assistant", "Answer $i.\n\n" + "A line of the answer. ".repeat(30), t0.plusSeconds(i * 120L + 60)))
        }
        model.handle(ThreadEvent.local("thread_generating", JsonValue.parse("""{"isGenerating":false}""")!!))
        ActivityScenario.launch(AlmaActivity::class.java).use { scenario ->
            scenario.onActivity { a ->
                a.setContent { CompositionLocalProvider(LocalApp provides app) { ProvideGlass { ChatView(app, model) } } }
            }
            waitUntil("the rail") { strip() != null }
            Thread.sleep(2500)
            val rest = strip()!!
            println("RAIL rest strip=${rest.toShortString()}")
            shot("rest")

            val f = field()!!
            tap(f.exactCenterX(), f.exactCenterY())
            waitUntil("the keyboard") { imeShown() }
            Thread.sleep(1500)
            val up = strip()!!
            println("RAIL keyboard strip=${up.toShortString()}")
            assertTrue("the strip moves up with the keyboard", up.bottom < rest.bottom)
            key(KeyEvent.KEYCODE_BACK)
            waitUntil("the keyboard gone") { !imeShown() }
            Thread.sleep(1500)
            val back = strip()!!
            println("RAIL back strip=${back.toShortString()}")
            assertEquals(rest, back)

            // Hold the strip a third of the way down, then slide up a little.
            val x = back.exactCenterX()
            val y = back.top + back.height() / 3f
            val down = SystemClock.uptimeMillis()
            touch(MotionEvent.ACTION_DOWN, down, x, y)
            Thread.sleep(450)
            touch(MotionEvent.ACTION_MOVE, down, x, y + 2)
            Thread.sleep(500)
            val first = card()
            println("RAIL held card=$first")
            shot("held")
            for (s in 1..6) { touch(MotionEvent.ACTION_MOVE, down, x, y - s * 15f); Thread.sleep(30) }
            Thread.sleep(500)
            val moved = card()
            println("RAIL moved card=$moved")
            assertNotNull(first)
            assertNotNull(moved)
            touch(MotionEvent.ACTION_UP, down, x, y - 90f)
            Thread.sleep(1500)
            val target = moved!!.substringAfter("text=").trim()
            val landed = textBounds(target.take(14))
            println("RAIL jumped to=\"${target.take(30)}\" at=${landed?.toShortString()}")
            assertNotNull("the picked message is on screen", landed)
            shot("jumped")
        }
    }

    /** The card's "k / n" and the message on it. */
    private fun card(): String? {
        val texts = ArrayList<String>()
        fun walk(n: AccessibilityNodeInfo?, d: Int) {
            if (n == null || d > 50) return
            n.text?.toString()?.let { texts.add(it) }
            for (c in 0 until n.childCount) walk(n.getChild(c), d + 1)
        }
        if (android.os.Build.VERSION.SDK_INT >= 34) automation.clearCache()
        automation.windows.forEach { walk(it.root, 0) }
        val i = texts.indexOfFirst { Regex("""^\d+ / \d+$""").matches(it) }
        if (i < 0) return null
        return "${texts[i]} text=${texts.getOrNull(i + 1)}"
    }

    private fun find(match: (AccessibilityNodeInfo) -> Boolean): Rect? {
        fun walk(n: AccessibilityNodeInfo?, d: Int): Rect? {
            if (n == null || d > 50) return null
            if (match(n)) { val r = Rect(); n.getBoundsInScreen(r); if (r.height() > 1) return r }
            for (c in 0 until n.childCount) walk(n.getChild(c), d + 1)?.let { return it }
            return null
        }
        if (android.os.Build.VERSION.SDK_INT >= 34) automation.clearCache()
        return automation.windows.firstNotNullOfOrNull { walk(it.root, 0) }
    }

    private fun strip() = find { it.contentDescription?.toString() == "Your Messages" }
    private fun field() = find { it.isEditable }
    private fun textBounds(t: String) = find { it.text?.toString()?.startsWith(t) == true }
    private fun imeShown() = automation.windows.any { it.type == android.view.accessibility.AccessibilityWindowInfo.TYPE_INPUT_METHOD }

    private fun shot(name: String) {
        val label = InstrumentationRegistry.getArguments().getString("label") ?: "run"
        val dir = java.io.File(instrumentation.targetContext.getExternalFilesDir(null), "rail").apply { mkdirs() }
        val f = java.io.File(dir, "$name.png")
        automation.takeScreenshot()?.let { b -> f.outputStream().use { b.compress(android.graphics.Bitmap.CompressFormat.PNG, 100, it) } }
        for (cmd in listOf("mkdir -p /data/local/tmp/rail-$label", "cp ${f.path} /data/local/tmp/rail-$label/")) {
            android.os.ParcelFileDescriptor.AutoCloseInputStream(automation.executeShellCommand(cmd)).use { it.readBytes() }
        }
    }

    private fun waitUntil(what: String, cond: () -> Boolean) {
        val end = SystemClock.uptimeMillis() + 30_000
        while (!cond()) {
            if (SystemClock.uptimeMillis() > end) throw AssertionError("timed out: $what")
            Thread.sleep(50)
        }
    }

    private fun touch(action: Int, down: Long, x: Float, y: Float) {
        val ev = MotionEvent.obtain(down, SystemClock.uptimeMillis(), action, x, y, 0)
        ev.source = InputDevice.SOURCE_TOUCHSCREEN
        automation.injectInputEvent(ev, true)
        ev.recycle()
    }

    private fun tap(x: Float, y: Float) {
        val down = SystemClock.uptimeMillis()
        touch(MotionEvent.ACTION_DOWN, down, x, y)
        Thread.sleep(40)
        touch(MotionEvent.ACTION_UP, down, x, y)
    }

    private fun key(code: Int) {
        val t = SystemClock.uptimeMillis()
        automation.injectInputEvent(KeyEvent(t, t, KeyEvent.ACTION_DOWN, code, 0), true)
        automation.injectInputEvent(KeyEvent(t, SystemClock.uptimeMillis(), KeyEvent.ACTION_UP, code, 0), true)
    }
}
