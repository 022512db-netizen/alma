package me.yetone.alma.chat

import android.view.ViewTreeObserver
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.Text
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

/**
 * A reader following a stream sees its newest line in every frame. The pin
 * used to land a frame after the longer text was laid out, so each token
 * pushed the end under the composer and then snapped it back: with
 * DeepSeek's fast thinking the last line looked stuck and the page shook
 * (Discord: tangcuyu). It also had the page drawn twice a step (postmortem
 * 436). Runs on the app's real frame clock and dispatcher, where that
 * ordering happens: under the test clock the old pin passed.
 */
@RunWith(AndroidJUnit4::class)
class StreamPinTest {
    private class Seen { val misses = mutableListOf<Int>(); var draws = 0 }

    /** [steps] steps of a reveal, [apart] frames from each other, followed as ChatView does. */
    private fun follow(steps: Int, apart: Int): Seen {
        val done = CountDownLatch(1)
        val seen = Seen()
        ActivityScenario.launch(ComponentActivity::class.java).use { scenario ->
            scenario.onActivity { activity ->
                val drawn = ViewTreeObserver.OnDrawListener { seen.draws += 1 }
                activity.setContent {
                    val state = rememberLazyListState()
                    var text by remember { mutableStateOf("thinking") }
                    var tick by remember { mutableIntStateOf(0) }
                    val stepPin = remember { StepPin() }
                    Box(Modifier.height(300.dp)) {
                        LazyColumn(state = state) {
                            items(20) { Spacer(Modifier.height(40.dp)) }
                            item { Text(text) }
                            item { Spacer(Modifier.height(1.dp)) }
                        }
                    }
                    PinOnTick({ tick }, state, { true }, { 21 }, stepPin)
                    PinOnStep(state, { true }, { 21 }) { stepPin.tick = tick }
                    LaunchedEffect(Unit) {
                        state.scrollToItem(21)
                        repeat(30) { withFrameNanos { } }
                        activity.window.decorView.viewTreeObserver.addOnDrawListener(drawn)
                        for (i in 0 until steps) {
                            withFrameNanos {
                                text += "\nline $i of the model's thinking"
                                tick += 1
                                TextPace.stepped()
                            }
                            repeat(apart) {
                                withFrameNanos {
                                    // What the last frame drew.
                                    val info = state.layoutInfo
                                    val end = info.visibleItemsInfo.lastOrNull()
                                    if (end == null || end.index != 21 || end.offset + end.size > info.viewportEndOffset) seen.misses += i
                                }
                            }
                        }
                        activity.window.decorView.viewTreeObserver.removeOnDrawListener(drawn)
                        done.countDown()
                    }
                }
            }
            assertTrue(done.await(20, TimeUnit.SECONDS))
        }
        return seen
    }

    @Test fun theEndStaysInViewWhileTheTextGrows() {
        val misses = follow(steps = 40, apart = 1).misses
        assertTrue("the end left the view in frames $misses", misses.isEmpty())
    }

    @Test fun aStepIsDrawnOnce() {
        val draws = follow(steps = 20, apart = 5).draws
        assertTrue("20 steps were drawn $draws times", draws in 20..23)
    }
}
