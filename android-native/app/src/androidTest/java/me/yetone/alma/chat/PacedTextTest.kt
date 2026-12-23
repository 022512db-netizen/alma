package me.yetone.alma.chat

import android.os.Handler
import android.os.Looper
import androidx.activity.compose.setContent
import androidx.compose.foundation.text.BasicText
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.test.core.app.ActivityScenario
import me.yetone.alma.app.AlmaActivity
import org.junit.Assert.assertEquals
import org.junit.Test

class PacedTextTest {
    @Volatile private var shown = ""

    /** Words that come in right after the step that wrote the last ones,
     *  before the page drew it, are written out too. */
    @Test fun moreBeforeTheFrameThatCaughtUp() {
        var text by mutableStateOf("one ")
        var left = 12
        val main = Handler(Looper.getMainLooper())
        val feed = object : Runnable {
            override fun run() {
                if (left > 0 && TextPace.reached("paced-test") == text.length) { left -= 1; text += "more " }
                if (left > 0) main.postDelayed(this, 1)
            }
        }
        ActivityScenario.launch(AlmaActivity::class.java).use { scenario ->
            scenario.onActivity { a ->
                a.setContent {
                    shown = rememberPacedText("paced-test", text, live = true)
                    BasicText(shown)
                }
                main.post(feed)
            }
            val whole = "one " + "more ".repeat(12)
            val end = System.currentTimeMillis() + 10_000
            while (shown != whole && System.currentTimeMillis() < end) Thread.sleep(50)
            assertEquals(whole, shown)
        }
    }
}
