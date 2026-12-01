package me.yetone.alma.agents

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.design.Theme
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** A `/loop` card opened: Run now sends its task once, without the
 *  interval, and says Sent. */
@RunWith(AndroidJUnit4::class)
class LoopRunNowShotTest {
    @get:Rule val rule = createComposeRule()

    private fun item(id: String, kind: HerdrChatItem.Kind, text: String) =
        HerdrChatItem(id, kind, text, emptyList(), null, false)

    @Test fun runNow() {
        val loop = "/loop 5m check the deploy and tell me if it failed"
        val items = listOf(
            item("l1", HerdrChatItem.Kind.Notice, loop),
            item("r1", HerdrChatItem.Kind.Assistant, "The deploy finished; nothing failed."),
            item("l2", HerdrChatItem.Kind.Notice, loop),
        )
        val groups = AgentChatGroup.grouping(items)
        val sent = mutableListOf<String>()
        rule.setContent {
            CompositionLocalProvider(LocalHerdrSendPrompt provides { sent += it }) {
                Column(
                    Modifier.fillMaxSize().background(Theme.Surface.background).padding(top = 48.dp, start = 16.dp, end = 16.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) { groups.forEach { AgentChatGroupView(it) } }
            }
        }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("ripple-shots")!!
        fun save(name: String) {
            rule.waitForIdle()
            Thread.sleep(500)
            val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
            File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        rule.onNodeWithText("run 2", substring = true).performClick()
        save("loop-1-open")
        rule.onNodeWithText("Run now").performClick()
        save("loop-2-sent")
        rule.onNodeWithText("Sent").assertExists()
        assertEquals(listOf("check the deploy and tell me if it failed"), sent)
    }
}
