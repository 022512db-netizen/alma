package me.yetone.alma.chat

import android.app.Activity
import android.graphics.Bitmap
import android.os.Handler
import android.os.Looper
import android.view.PixelCopy
import androidx.activity.compose.setContent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.core.app.ActivityScenario
import me.yetone.alma.app.AlmaActivity
import me.yetone.alma.design.LocalDark
import kotlinx.coroutines.runBlocking
import me.yetone.alma.markdown.Favicons
import me.yetone.alma.markdown.MarkdownText
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

/**
 * A reply being written out keeps what stands from step to step
 * (markdown/StreamedDoc.kt) and draws each block in a layer of its own. At
 * any point of it the page has to look, to the pixel, like the same words
 * shown fresh, and once finished like a reply read from history.
 */
class StreamedLookTest {
    private val sample = """
# A heading, 标题

A paragraph with **bold**, *italic*, ~~struck~~, `code` and a [link](https://example.com). 中文和 English 混排，长到要换行，这样最后一行会一直变。

- first item
- second item with **bold** words
    - nested one
    - nested two, `inline`
- [x] done
- [ ] not done

1. one
2. two
3. three

> A quote with **bold** words,
> over two lines.

| Name | Value |
| :--- | ---: |
| alpha | 1 |
| beta | 22 |

---

```kotlin
fun main() {
    println("hello")
}
```

## Another heading

The last paragraph, after everything else, which is still being written.
""".trim()

    private data class Page(val run: Int, val text: String, val streaming: Boolean, val dark: Boolean)

    private var page by mutableStateOf(Page(0, "", true, false))

    private fun shot(a: Activity): IntArray {
        val w = a.window.decorView
        val bmp = Bitmap.createBitmap(w.width, w.height, Bitmap.Config.ARGB_8888)
        val got = CountDownLatch(1)
        var result = -1
        PixelCopy.request(a.window, bmp, { result = it; got.countDown() }, Handler(Looper.getMainLooper()))
        assertTrue(got.await(5, TimeUnit.SECONDS))
        assertEquals(PixelCopy.SUCCESS, result)
        return IntArray(bmp.width * bmp.height).also { bmp.getPixels(it, 0, bmp.width, 0, 0, bmp.width, bmp.height) }
    }

    /** Waits until the page last asked for is on the screen: two whole frames
     *  (what [show] set is composed in the first or the second). Without it a
     *  slow first draw looked like a page standing still. */
    private fun drawn(a: Activity) = repeat(2) {
        val committed = CountDownLatch(1)
        a.runOnUiThread {
            val v = a.window.decorView
            v.viewTreeObserver.registerFrameCommitCallback { committed.countDown() }
            v.invalidate()
        }
        assertTrue("no frame drawn", committed.await(10, TimeUnit.SECONDS))
    }

    /** The page once it has stopped changing (code is coloured a little later). */
    private fun settled(a: Activity): IntArray {
        drawn(a)
        Thread.sleep(150)
        var last = shot(a)
        repeat(30) {
            Thread.sleep(120)
            val next = shot(a)
            if (next.contentEquals(last)) return next
            last = next
        }
        throw AssertionError("the page never stood still")
    }

    /** Fails unless the two are the same to the pixel; says where they differ and keeps both pictures. */
    private fun assertSame(a: Activity, what: String, stepped: IntArray, fresh: IntArray) {
        val n = stepped.indices.count { stepped[it] != fresh[it] }
        if (n == 0) return
        val w = a.window.decorView.width
        val rows = stepped.indices.filter { stepped[it] != fresh[it] }.map { it / w }
        for ((name, px) in listOf("stepped" to stepped, "fresh" to fresh)) {
            java.io.File(a.getExternalFilesDir(null), "look-$name.png").outputStream().use {
                Bitmap.createBitmap(px, w, px.size / w, Bitmap.Config.ARGB_8888).compress(Bitmap.CompressFormat.PNG, 100, it)
            }
        }
        throw AssertionError("$n pixels differ $what, rows ${rows.min()}..${rows.max()}")
    }

    private fun inkOf(px: IntArray) = px.count { it != px[px.size - 1] }

    private fun show(scenario: ActivityScenario<AlmaActivity>, p: Page) = scenario.onActivity { page = p }

    @Test fun writtenInStepsLooksLikeShownWhole() {
        ActivityScenario.launch(AlmaActivity::class.java).use { scenario ->
            lateinit var activity: Activity
            scenario.onActivity { a ->
                activity = a
                a.setContent {
                    val p = page
                    CompositionLocalProvider(LocalDark provides p.dark, LocalDensity provides Density(1.6f)) {
                        Box(Modifier.fillMaxSize().background(if (p.dark) Color.Black else Color.White).padding(top = 60.dp, start = 16.dp, end = 16.dp)) {
                            key(p.run) { MarkdownText(p.text, p.streaming) }
                        }
                    }
                }
            }
            // The link's site icon comes over the network and moves its line when it does (11,751 pixels at 181 letters): have it first.
            runBlocking { Favicons.glyph("example.com") }
            var run = 0
            var looked = 0
            var before: IntArray? = null
            for (dark in listOf(false, true)) {
                val written = ++run
                val stops = (1..12).map { sample.length * it / 12 }
                var at = 0
                for (stop in stops) {
                    while (at < stop) {
                        at = minOf(stop, at + 9)
                        show(scenario, Page(written, sample.substring(0, at), true, dark))
                        Thread.sleep(20)
                    }
                    val stepped = settled(activity)
                    show(scenario, Page(++run, sample.substring(0, stop), true, dark))
                    val fresh = settled(activity)
                    assertTrue("nothing drawn at $stop", inkOf(fresh) > 200)
                    assertSame(activity, "at $stop, dark=$dark", stepped, fresh)
                    assertTrue("the page did not change by $stop", before?.contentEquals(fresh) != true)
                    before = fresh
                    looked += 1
                    // Back to the one being written: from the start again, in steps.
                    show(scenario, Page(written, sample.substring(0, minOf(9, stop)), true, dark))
                    at = 9
                }
                while (at < sample.length) {
                    at = minOf(sample.length, at + 9)
                    show(scenario, Page(written, sample.substring(0, at), true, dark))
                    Thread.sleep(20)
                }
                show(scenario, Page(written, sample, false, dark))
                val ended = settled(activity)
                show(scenario, Page(++run, sample, false, dark))
                assertSame(activity, "once finished, dark=$dark", ended, settled(activity))
            }
            println("LOOK compared $looked stops")
        }
    }
}
