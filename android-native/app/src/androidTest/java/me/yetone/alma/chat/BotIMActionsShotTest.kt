package me.yetone.alma.chat

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.time.Instant
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import me.yetone.alma.support.JsonValue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** A bot DM's bubbles (BotIMChat.kt): a reply carries the message it answers
 *  at its top, and a long press on a bubble opens its menu. Screenshots for
 *  the eye, light and dark, in the app's files dir under bot-im-actions. */
@RunWith(AndroidJUnit4::class)
class BotIMActionsShotTest {
    @get:Rule val rule = createComposeRule()

    @Test fun replyQuoteAndMenu() {
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("bot-im-actions")!!
        val at = Instant.parse("2026-12-21T17:25:00Z")
        val words = "Hey! It's past 1am — can't sleep? 😪"
        val bot = JsonValue.of("botId" to "designer", "slug" to "designer", "name" to "Designer")
        val msgs = listOf(
            ChatMessage(
                "b1", "t1", MessageRole.Assistant, listOf(Part(index = 0, kind = PartKind.Text, text = "$words\n\n")),
                MessageMetadata(JsonValue.of("botAuthor" to bot)), at,
            ),
            ChatMessage(
                "u1", "t1", MessageRole.User, listOf(Part(index = 0, kind = PartKind.Text, text = "keep going")),
                MessageMetadata(JsonValue.of("replyTo" to mapOf("messageId" to "b1", "threadId" to "t1", "role" to "assistant", "excerpt" to words))),
                at.plusSeconds(30),
            ),
        )
        val rows = BotIMChat.rows(msgs).filterNotNull()
        var dark by mutableStateOf(false)
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark) {
                Column(Modifier.fillMaxWidth().background(Theme.Personal.page).padding(vertical = 20.dp)) {
                    rows.forEach { BotIMRowView(it, group = false) }
                }
            }
        }
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            rule.waitForIdle()
            // The reply's quote repeats the original's words in its bubble.
            rule.onAllNodesWithText(words).assertCountEquals(2)
            val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
            File(dir, "bot-im-actions-$scheme.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        // A long press on the bot's bubble opens its menu.
        rule.onAllNodesWithText(words)[0].performTouchInput { longClick(durationMillis = 1000) }
        rule.waitForIdle()
        rule.onNodeWithText("Copy").assertExists()
        val bmp = androidx.test.platform.app.InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
        File(dir, "bot-im-menu-dark.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }
}
