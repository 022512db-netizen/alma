package me.yetone.alma.chat

import android.content.Intent
import android.graphics.Bitmap
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasScrollAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTextInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.ProvideGlass
import me.yetone.alma.networking.ThreadEvent
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.JsonValue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/**
 * The composer over a long reply with the keyboard up: the rows scrolled
 * under it must not read through the field (Discord: flyingcrp, "安卓的输入框
 * 透明的会干扰输入"). A chat holding a widget has no blur source, and the
 * glass used to draw nothing at all there; a plain chat blurs.
 */
@RunWith(AndroidJUnit4::class)
class ComposerBackdropShotTest {
    @get:Rule val rule = createComposeRule()

    private val dir: File
        get() = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("composer-backdrop")!!

    private val reply = (1..14).joinToString("\n\n") { i ->
        "第 $i 段：这是一段很长的回复，用来铺满整个屏幕，让文字一直滚到输入框的下面。The quick brown fox jumps over the lazy dog, again and again, line $i."
    }

    private fun message(id: String, role: String, parts: String) = ThreadEvent.local(
        "message_added",
        JsonValue.parse(
            """{"id":"$id","threadId":"backdrop","createdAt":"2026-11-25T08:00:00Z","metadata":{},
               "message":{"role":"$role","parts":[$parts]}}""",
        )!!,
    )

    private fun text(s: String) = """{"type":"text","text":${JsonValue.Str(s).text},"state":"done"}"""

    private fun shot(widget: Boolean, dark: Boolean): Bitmap {
        DevFlags.load(Intent().putExtra("ALMA_DEV_KEYBOARD_INSET", "260"))
        val app = AppModel()
        val model = ThreadModel.draft("backdrop", null, app, lazy = true)
        model.handle(message("u1", "user", text("帮我写一段长一点的说明")))
        val widgetPart = if (widget) {
            """{"type":"tool-widgetRenderer","toolCallId":"w1","state":"output-available",
                "input":{"html":"<div>chart</div>"},"output":{}},"""
        } else ""
        model.handle(message("a1", "assistant", widgetPart + text(reply)))
        model.handle(ThreadEvent.local("thread_generating", JsonValue.parse("""{"isGenerating":false}""")!!))
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark) {
                ProvideGlass {
                    CompositionLocalProvider(LocalApp provides app) { ChatView(app, model) }
                }
            }
        }
        rule.waitForIdle()
        rule.onNode(hasSetTextAction()).performTextInput("我正在输入的这句话要看得清楚")
        // Back from the end a little, so the reply runs on under the field.
        rule.onAllNodes(hasScrollAction()).onFirst().performTouchInput { swipeDown(centerY - 200f, centerY + 120f, 400) }
        rule.mainClock.advanceTimeBy(1500)
        rule.waitForIdle()
        Thread.sleep(500)
        val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
        val name = "backdrop-${if (widget) "widget" else "plain"}-${if (dark) "dark" else "light"}"
        File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        return bmp
    }

    @Test fun plainLight() { shot(widget = false, dark = false) }
    @Test fun plainDark() { shot(widget = false, dark = true) }
    @Test fun widgetLight() { shot(widget = true, dark = false) }
    @Test fun widgetDark() { shot(widget = true, dark = true) }
}
