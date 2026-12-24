package me.yetone.alma.chat

import android.graphics.Bitmap
import android.graphics.Color
import android.util.Base64
import androidx.activity.compose.BackHandler
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.MutableState
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.test.ext.junit.runners.AndroidJUnit4
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.ProvideGlass
import me.yetone.alma.networking.ThreadEvent
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.ByteArrayOutputStream
import java.time.Instant

/** An unsent message's Edit: its photos and files are back as chips. */
@RunWith(AndroidJUnit4::class)
class AttachmentChipsTest {
    @get:Rule val rule = createComposeRule()

    private fun photo(seed: Int): String {
        val b = Bitmap.createBitmap(1600, 1200, Bitmap.Config.ARGB_8888)
        val r = java.util.Random(seed.toLong())
        val c = android.graphics.Canvas(b)
        val p = android.graphics.Paint()
        c.drawColor(Color.rgb(40 * seed, 90, 140))
        repeat(4000) { p.color = r.nextInt() or (0xFF shl 24); val x = r.nextFloat() * 1600; val y = r.nextFloat() * 1200; c.drawRect(x, y, x + 40, y + 30, p) }
        val out = ByteArrayOutputStream().also { b.compress(Bitmap.CompressFormat.JPEG, 85, it) }.toByteArray()
        return "data:image/jpeg;base64," + Base64.encodeToString(out, Base64.NO_WRAP)
    }

    @Suppress("UNCHECKED_CAST")
    private fun refill(model: ThreadModel, r: ThreadModel.Refill) {
        val f = ThreadModel::class.java.getDeclaredField("refill\$delegate").apply { isAccessible = true }
        (f.get(model) as MutableState<ThreadModel.Refill?>).value = r
    }

    @Test fun anUnsentMessagesFilesComeBackAsChips() {
        val app = AppModel()
        val model = ThreadModel.draft("chips", null, app, lazy = true)
        model.handle(ThreadEvent.local(
            "message_added",
            JsonValue.parse(
                """{"id":"u0","threadId":"chips","createdAt":"${Instant.now().minusSeconds(600)}","metadata":{},
                   "message":{"role":"user","parts":[{"type":"text","text":"hello","state":"done"}]}}""",
            )!!,
        ))
        model.handle(ThreadEvent.local("thread_generating", JsonValue.parse("""{"isGenerating":false}""")!!))
        rule.setContent {
            BackHandler(true) {}
            CompositionLocalProvider(LocalApp provides app) { ProvideGlass { ChatView(app, model) } }
        }
        rule.waitForIdle()

        val files = (1..3).map { FileAttachment("image/jpeg", photo(it), "photo-$it.jpg") } +
            FileAttachment("text/plain", "data:text/plain;base64," + Base64.encodeToString(ByteArray(2000), Base64.NO_WRAP), "notes.txt") +
            FileAttachment("image/png", "data:image/png;base64," + Base64.encodeToString(ByteArray(3000), Base64.NO_WRAP), "broken.png")
        rule.runOnUiThread { refill(model, ThreadModel.Refill("three photos", files, 1)) }
        rule.waitUntil(10_000) { rule.onAllNodesWithTag("composerAttachmentImage", useUnmergedTree = true).fetchSemanticsNodes().size == 3 }
        rule.waitForIdle()
        rule.waitUntil(5_000) { rule.onAllNodes(hasText("broken.png"), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty() }
        rule.onNode(hasText("notes.txt"), useUnmergedTree = true).assertExists()
        rule.onNode(hasSetTextAction() and hasText("three photos")).assertExists()
        assertEquals(3, rule.onAllNodes(hasTestTag("composerAttachmentImage"), useUnmergedTree = true).fetchSemanticsNodes().size)
    }
}
