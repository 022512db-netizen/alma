package me.yetone.alma.design

import android.graphics.Bitmap
import android.os.SystemClock
import android.view.MotionEvent
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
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

/** A finger's wake through a chat (TouchRipple), on the real frame clock: a
 *  drag across the list (sideways, so it does not scroll and frames
 *  compare), a screenshot of the V behind the finger mid-drag, then
 *  screenshots as it rounds into rings and settles, to look at by eye.
 *  The rows bend under the wake, move as it spreads, and lie exactly as
 *  before once it has run out. */
@RunWith(AndroidJUnit4::class)
class TouchRippleShotTest {
    @Test fun wake() {
        val inst = InstrumentationRegistry.getInstrumentation()
        val lines = List(30) { i ->
            if (i % 3 == 2) "Rebuilt the vendored framework for every slice; the archive passes again and the upload is waiting for review."
            else "Line $i — the linker skips the iOS 15 slice once the deployment target is 17."
        }
        ActivityScenario.launch(ComponentActivity::class.java).use { scenario ->
            var w = 0; var h = 0
            scenario.onActivity { activity ->
                activity.setContent {
                    CompositionLocalProvider(LocalDark provides false) {
                        Box(Modifier.fillMaxSize().background(Theme.Surface.background)) {
                            LazyColumn(
                                Modifier.fillMaxSize().touchRipple(),
                                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 48.dp, bottom = 120.dp),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                items(lines.size) { Text(lines[it], fontSize = 16.sp, color = Theme.Text.primary) }
                            }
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
            val dir = inst.targetContext.getExternalFilesDir("touch-ripple-shots")!!
            dir.listFiles()?.filter { it.name.startsWith("wake-") }?.forEach { it.delete() }
            fun save(name: String, b: Bitmap) = File(dir, "$name.png").outputStream().use { b.compress(Bitmap.CompressFormat.PNG, 100, it) }
            save("wake-still", still)
            send(MotionEvent.ACTION_DOWN, w * 0.12f)
            var dragging: Bitmap? = null
            for (i in 1..24) {
                SystemClock.sleep(16)
                send(MotionEvent.ACTION_MOVE, w * (0.12f + 0.03f * i))
                // The V behind the finger, mid-drag.
                if (i == 16) dragging = ui.takeScreenshot()
            }
            send(MotionEvent.ACTION_UP, w * 0.84f)
            val start = SystemClock.uptimeMillis()
            val shots = mutableListOf<Bitmap>()
            for (ms in listOf(60L, 250L, 500L)) {
                val wait = ms - (SystemClock.uptimeMillis() - start)
                if (wait > 0) SystemClock.sleep(wait)
                val b = ui.takeScreenshot()
                shots += b
                save("wake-%04d".format(ms), b)
            }
            save("wake-drag", dragging!!)
            // The list only: the status bar's clock may tick meanwhile.
            fun same(a: Bitmap, b: Bitmap): Boolean {
                val top = a.height / 8; val n = a.height * 3 / 4
                return Bitmap.createBitmap(a, 0, top, a.width, n).sameAs(Bitmap.createBitmap(b, 0, top, b.width, n))
            }
            assertTrue("the finger left no wake as it slid", !same(dragging!!, still))
            assertTrue("the drag never bent the rows", !same(shots[0], still))
            assertTrue("the wake did not move as it spread", !same(shots[0], shots[1]) && !same(shots[1], shots[2]))
            // The water calms within a few seconds (longer on a loaded
            // emulator, whose frames come slowly).
            var settled = false
            while (!settled && SystemClock.uptimeMillis() - start < 10_000) {
                SystemClock.sleep(250)
                val b = ui.takeScreenshot()
                settled = same(b, still)
                if (settled) save("wake-settled-%04d".format(SystemClock.uptimeMillis() - start), b)
            }
            assertTrue("the rows did not settle back after the wake", settled)
        }
    }

    /** A fingertip tapping the list: rings run out from where it touched,
     *  move, and settle back to still. */
    @Test fun tap() {
        val inst = InstrumentationRegistry.getInstrumentation()
        val lines = List(30) { "Line $it — the linker skips the iOS 15 slice once the deployment target is 17." }
        ActivityScenario.launch(ComponentActivity::class.java).use { scenario ->
            var w = 0; var h = 0
            scenario.onActivity { activity ->
                activity.setContent {
                    CompositionLocalProvider(LocalDark provides false) {
                        Box(Modifier.fillMaxSize().background(Theme.Surface.background)) {
                            LazyColumn(
                                Modifier.fillMaxSize().touchRipple(),
                                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 48.dp, bottom = 120.dp),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                items(lines.size) { Text(lines[it], fontSize = 16.sp, color = Theme.Text.primary) }
                            }
                        }
                    }
                }
            }
            inst.waitForIdleSync()
            SystemClock.sleep(800)
            scenario.onActivity { w = it.window.decorView.width; h = it.window.decorView.height }
            val ui = inst.uiAutomation
            val still = ui.takeScreenshot()
            val dir = inst.targetContext.getExternalFilesDir("touch-ripple-shots")!!
            fun save(name: String, b: Bitmap) = File(dir, "$name.png").outputStream().use { b.compress(Bitmap.CompressFormat.PNG, 100, it) }
            val x = w * 0.5f; val y = h * 0.45f
            val downAt = SystemClock.uptimeMillis()
            fun send(action: Int) {
                val e = MotionEvent.obtain(downAt, SystemClock.uptimeMillis(), action, x, y, 0)
                inst.sendPointerSync(e); e.recycle()
            }
            // A quick tap: the fingertip touches the water as it lifts.
            send(MotionEvent.ACTION_DOWN)
            SystemClock.sleep(60)
            send(MotionEvent.ACTION_UP)
            val start0 = SystemClock.uptimeMillis()
            val shots = mutableListOf<Bitmap>()
            for (ms in listOf(80L, 200L, 400L, 700L)) {
                val wait = ms - (SystemClock.uptimeMillis() - start0)
                if (wait > 0) SystemClock.sleep(wait)
                shots += ui.takeScreenshot()
            }
            shots.forEachIndexed { i, b -> save("tap-$i", b) }
            fun same(a: Bitmap, b: Bitmap): Boolean {
                val top = a.height / 8; val n = a.height * 3 / 4
                return Bitmap.createBitmap(a, 0, top, a.width, n).sameAs(Bitmap.createBitmap(b, 0, top, b.width, n))
            }
            // A loaded emulator may draw the first rings a frame or two late.
            assertTrue("a touch stirred no rings", shots.take(3).any { !same(it, still) })
            assertTrue("the rings did not move", shots.zipWithNext().any { (a, b) -> !same(a, b) })
            val start = SystemClock.uptimeMillis()
            var settled = false
            while (!settled && SystemClock.uptimeMillis() - start < 10_000) {
                SystemClock.sleep(250)
                settled = same(ui.takeScreenshot(), still)
            }
            assertTrue("the rows did not settle back after the rings", settled)
        }
    }

    /** A long press on a row under the water still reaches the row (its
     *  menu: Copy, Select Text), with the touch's rings stirring meanwhile. */
    @OptIn(ExperimentalFoundationApi::class)
    @Test fun longPress() {
        val inst = InstrumentationRegistry.getInstrumentation()
        var longPressed = -1
        ActivityScenario.launch(ComponentActivity::class.java).use { scenario ->
            var w = 0; var h = 0
            scenario.onActivity { activity ->
                activity.setContent {
                    CompositionLocalProvider(LocalDark provides false) {
                        Box(Modifier.fillMaxSize().background(Theme.Surface.background)) {
                            LazyColumn(
                                Modifier.fillMaxSize().touchRipple(),
                                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 48.dp, bottom = 120.dp),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                items(30) { i ->
                                    Text("Line $i — the linker skips the iOS 15 slice once the deployment target is 17.",
                                        Modifier.fillMaxWidth().combinedClickable(onLongClick = { longPressed = i }) {},
                                        fontSize = 16.sp, color = Theme.Text.primary)
                                }
                            }
                        }
                    }
                }
            }
            inst.waitForIdleSync()
            SystemClock.sleep(800)
            scenario.onActivity { w = it.window.decorView.width; h = it.window.decorView.height }
            val x = w * 0.5f; val y = h * 0.45f
            val downAt = SystemClock.uptimeMillis()
            fun send(action: Int) {
                val e = MotionEvent.obtain(downAt, SystemClock.uptimeMillis(), action, x, y, 0)
                inst.sendPointerSync(e); e.recycle()
            }
            send(MotionEvent.ACTION_DOWN)
            SystemClock.sleep(900)
            send(MotionEvent.ACTION_UP)
            inst.waitForIdleSync()
            assertTrue("a long press under the water never reached its row", longPressed >= 0)
        }
    }
}
