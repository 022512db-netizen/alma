package me.yetone.alma.chat

import android.content.Intent
import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.CompositionLocalProvider
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.time.LocalDateTime
import java.time.ZoneId
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.ProvideGlass
import me.yetone.alma.networking.ThreadEvent
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/**
 * A greeting at Christmas: the reply hangs a stocking where its marker is,
 * and it snows over the chat, on Christmas only. The app's own clock runs
 * here (no test rule), so the snow is seen falling; the device's animations
 * must be on. iOS: ChristmasTests.testAGreetingAtChristmasSnows.
 */
@RunWith(AndroidJUnit4::class)
class ChristmasShotTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val dir: File get() = instrumentation.targetContext.getExternalFilesDir("christmas")!!

    private fun message(id: String, role: String, text: String) = ThreadEvent.local(
        "message_added",
        JsonValue.parse(
            """{"id":"$id","threadId":"xmas","createdAt":"2026-12-24T12:00:00Z","metadata":{},
               "message":{"role":"$role","parts":[{"type":"text","text":${JsonValue.Str(text).text},"state":"done"}]}}""",
        )!!,
    )

    private fun screen(): Bitmap = instrumentation.uiAutomation.takeScreenshot().copy(Bitmap.Config.ARGB_8888, false)

    /** How many of the page's sampled points changed. */
    private fun changed(a: Bitmap, b: Bitmap): Int {
        var n = 0
        for (y in a.height / 3 until a.height * 2 / 3 step 3) for (x in 0 until a.width step 3) if (a.getPixel(x, y) != b.getPixel(x, y)) n++
        return n
    }

    private fun shot(name: String, day: Int, dark: Boolean, snows: Boolean) {
        val at = LocalDateTime.of(2026, 12, day, 20, 0).atZone(ZoneId.systemDefault()).toEpochSecond()
        DevFlags.load(Intent().putExtra("ALMA_DEV_CHRISTMAS", "$at"))
        ActivityScenario.launch(ComponentActivity::class.java).use { scenario ->
            scenario.onActivity { activity ->
                activity.enableEdgeToEdge()
                val app = AppModel()
                val model = ThreadModel.draft("xmas", null, app, lazy = true)
                model.handle(message("u1", "user", "你好"))
                model.handle(message("a1", "assistant", "<span christmas>\n\n圣诞快乐！今晚想聊点什么？我可以帮你写贺卡，也可以陪你把手上的事收个尾。"))
                model.handle(ThreadEvent.local("thread_generating", JsonValue.parse("""{"isGenerating":false}""")!!))
                activity.setContent {
                    CompositionLocalProvider(LocalDark provides dark) {
                        ProvideGlass {
                            CompositionLocalProvider(LocalApp provides app) { ChatView(app, model) }
                        }
                    }
                }
            }
            Thread.sleep(4000)
            val a = screen()
            Thread.sleep(400)
            val b = screen()
            File(dir, "android-$name.png").outputStream().use { b.compress(Bitmap.CompressFormat.PNG, 100, it) }
            val moved = changed(a, b)
            if (snows) assertTrue("$name: the snow falls ($moved points changed)", moved > 40) else assertEquals("$name: nothing moves", 0, moved)
        }
    }

    @Test fun light() = shot("light", 24, dark = false, snows = true)
    @Test fun dark() = shot("dark", 25, dark = true, snows = true)
    @Test fun theDayAfter() = shot("after", 26, dark = false, snows = false)
}
