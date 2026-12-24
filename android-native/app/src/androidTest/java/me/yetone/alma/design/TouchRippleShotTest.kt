package me.yetone.alma.design

import android.graphics.Bitmap
import android.os.SystemClock
import android.view.MotionEvent
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.material3.Text
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.time.Instant
import me.yetone.alma.chat.*
import me.yetone.alma.support.JsonValue

/** A finger's wake through a chat (TouchRipple), on the real frame clock: a
 *  drag across the list (sideways, so it does not scroll and frames
 *  compare), then screenshots as its rings spread and settle, to look at by
 *  eye. The rows bend under the wake, move as it spreads, and lie exactly
 *  as before once it has run out. */
@RunWith(AndroidJUnit4::class)
class TouchRippleShotTest {
    private val lines = List(30) { i ->
        if (i % 3 == 2) "Rebuilt the vendored framework for every slice; the archive passes again and the upload is waiting for review."
        else "Line $i — the linker skips the iOS 15 slice once the deployment target is 17."
    }

    @Test fun wake() = wake("wake") { items(lines.size) { Text(lines[it], fontSize = 16.sp, color = Theme.Text.primary) } }

    /** A bot DM's bubbles take the same wake (X: @zzzjjyxx). */
    @Test fun wakeThroughABotsBubbles() {
        val bot = JsonValue.of("botId" to "designer", "slug" to "designer", "name" to "Designer")
        val at = Instant.parse("2026-12-24T04:00:00Z")
        val rows = BotIMChat.rows(lines.take(12).mapIndexed { i, words ->
            val mine = i % 4 == 3
            ChatMessage(
                "m$i", "t1", if (mine) MessageRole.User else MessageRole.Assistant,
                listOf(Part(index = 0, kind = PartKind.Text, text = words)),
                MessageMetadata(if (mine) JsonValue.of() else JsonValue.of("botAuthor" to bot)), at.plusSeconds(20L * i),
            )
        }).filterNotNull()
        wake("bot-wake") { items(rows.size) { BotIMRowView(rows[it], group = false) } }
    }

    private fun wake(name: String, rows: LazyListScope.() -> Unit) {
        val inst = InstrumentationRegistry.getInstrumentation()
        // Off unless someone turns it on in Settings → Appearance.
        val was = ChatWater.on
        inst.runOnMainSync { ChatWater.set(true) }
        try { drag(name, rows) } finally { inst.runOnMainSync { ChatWater.set(was) } }
    }

    private fun drag(name: String, rows: LazyListScope.() -> Unit) {
        val inst = InstrumentationRegistry.getInstrumentation()
        ActivityScenario.launch(ComponentActivity::class.java).use { scenario ->
            var w = 0; var h = 0
            scenario.onActivity { activity ->
                activity.setContent {
                    CompositionLocalProvider(LocalDark provides false, LocalChatCanvas provides true) {
                        Box(Modifier.fillMaxSize().background(Theme.Surface.background)) {
                            LazyColumn(
                                Modifier.fillMaxSize().touchRipple(),
                                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 48.dp, bottom = 120.dp),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                                content = rows,
                            )
                        }
                    }
                }
                w = activity.window.decorView.width; h = activity.window.decorView.height
            }
            inst.waitForIdleSync()
            SystemClock.sleep(800)
            scenario.onActivity { w = it.window.decorView.width; h = it.window.decorView.height }
            val ui = inst.uiAutomation
            val still = ui.takeScreenshot()

            // A finger sliding sideways across the middle, in real time.
            val y = h * 0.4f
            val downAt = SystemClock.uptimeMillis()
            fun send(action: Int, x: Float) {
                val e = MotionEvent.obtain(downAt, SystemClock.uptimeMillis(), action, x, y, 0)
                inst.sendPointerSync(e); e.recycle()
            }
            send(MotionEvent.ACTION_DOWN, w * 0.12f)
            for (i in 1..24) { SystemClock.sleep(16); send(MotionEvent.ACTION_MOVE, w * (0.12f + 0.03f * i)) }
            send(MotionEvent.ACTION_UP, w * 0.84f)

            val dir = inst.targetContext.getExternalFilesDir("touch-ripple-shots")!!
            dir.listFiles()?.forEach { if (it.name.startsWith("$name-")) it.delete() }
            fun save(shot: String, b: Bitmap) = File(dir, "$name-$shot.png").outputStream().use { b.compress(Bitmap.CompressFormat.PNG, 100, it) }
            save("still", still)
            val start = SystemClock.uptimeMillis()
            val shots = mutableListOf<Bitmap>()
            for (ms in listOf(60L, 250L, 500L)) {
                val wait = ms - (SystemClock.uptimeMillis() - start)
                if (wait > 0) SystemClock.sleep(wait)
                val b = ui.takeScreenshot()
                shots += b
                save("%04d".format(ms), b)
            }
            // The list only: the status bar's clock may tick meanwhile.
            fun same(a: Bitmap, b: Bitmap): Boolean {
                val top = a.height / 8; val n = a.height * 3 / 4
                return Bitmap.createBitmap(a, 0, top, a.width, n).sameAs(Bitmap.createBitmap(b, 0, top, b.width, n))
            }
            assertTrue("the drag never bent the rows", !same(shots[0], still))
            assertTrue("the wake did not move as it spread", !same(shots[0], shots[1]) && !same(shots[1], shots[2]))
            // The water calms within a few seconds (longer on a loaded
            // emulator, whose frames come slowly).
            var settled = false
            while (!settled && SystemClock.uptimeMillis() - start < 10_000) {
                SystemClock.sleep(250)
                val b = ui.takeScreenshot()
                settled = same(b, still)
                if (settled) save("settled-%04d".format(SystemClock.uptimeMillis() - start), b)
            }
            assertTrue("the rows did not settle back after the wake", settled)
        }
    }
}
