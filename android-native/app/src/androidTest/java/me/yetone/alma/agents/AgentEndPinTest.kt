package me.yetone.alma.agents

import android.os.Handler
import android.os.Looper
import androidx.activity.compose.setContent
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.dp
import androidx.test.core.app.ActivityScenario
import me.yetone.alma.app.AlmaActivity
import me.yetone.alma.chat.pinsOnInset
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The end of a followed chat, in every frame drawn as rows and room are added to it (postmortem 438). */
class AgentEndPinTest {
    private fun below(list: LazyListState): Int {
        val info = list.layoutInfo
        val last = info.visibleItemsInfo.lastOrNull() ?: return 0
        if (last.index < info.totalItemsCount - 1) return Int.MAX_VALUE
        return last.offset + last.size - info.viewportEndOffset
    }

    /** A new row is drawn once, where it stays: never under the composer first. */
    @Test fun aNewRowIsDrawnInPlaceAndOnce() {
        var rows by mutableStateOf((0 until 40).toList())
        val list = LazyListState()
        val main = Handler(Looper.getMainLooper())
        var added = 0
        var draws = 0
        var under = 0
        ActivityScenario.launch(AlmaActivity::class.java).use { scenario ->
            scenario.onActivity { a ->
                a.setContent {
                    PinEndOnChange(list, rows) { rows.size - 1 }
                    LazyColumn(Modifier.fillMaxSize(), state = list) {
                        items(rows, key = { it }) { Box(Modifier.fillMaxWidth().height(60.dp)) }
                    }
                }
                a.window.decorView.viewTreeObserver.addOnDrawListener {
                    if (added > 0) { draws += 1; if (below(list) > 0) under += 1 }
                }
            }
            Thread.sleep(1000)
            repeat(12) {
                main.post { added += 1; rows = rows + rows.size }
                Thread.sleep(120)
            }
            Thread.sleep(300)
            assertEquals("frames with the new row under the edge", 0, under)
            assertEquals(12, added)
            assertTrue("$added rows were drawn $draws times", draws in 1..added + 3)
        }
    }

    /** Room that grows in under the last row lifts it as it grows. */
    @Test fun roomGrowingUnderTheEndIsFollowed() {
        var on by mutableStateOf(false)
        val list = LazyListState()
        var draws = 0
        var under = 0
        ActivityScenario.launch(AlmaActivity::class.java).use { scenario ->
            scenario.onActivity { a ->
                a.setContent {
                    val room by animateDpAsState(if (on) 44.dp else 1.dp, tween(250), label = "room")
                    val density = LocalDensity.current
                    PinEndOnChange(list, true) { 40 }
                    LazyColumn(Modifier.fillMaxSize().pinsOnInset(list, { with(density) { room.toPx() } }) { 40 }, state = list) {
                        items(40) { Box(Modifier.fillMaxWidth().height(60.dp)) }
                        item { Spacer(Modifier.fillMaxWidth().height(room)) }
                    }
                }
                a.window.decorView.viewTreeObserver.addOnDrawListener {
                    if (on) { draws += 1; if (below(list) > 0) under += 1 }
                }
            }
            Thread.sleep(1000)
            scenario.onActivity { on = true }
            Thread.sleep(900)
            assertTrue("the room never grew ($draws draws)", draws > 5)
            assertEquals("of $draws frames, with the end under the edge", 0, under)
        }
    }
}
