package me.yetone.alma.chat

import androidx.activity.compose.BackHandler
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextReplacement
import androidx.test.ext.junit.runners.AndroidJUnit4
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.ProvideGlass
import me.yetone.alma.networking.ThreadEvent
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.time.Instant

/**
 * What the composer shows as words are typed into it and taken out again:
 * the placeholder, the optimize button, the draft kept for the thread. The
 * composer's body no longer runs again on each key (it read the text for
 * them all), so each of these follows the text on its own; a key that
 * changes none of them leaves the body alone.
 */
@RunWith(AndroidJUnit4::class)
class ComposerTypingTest {
    @get:Rule val rule = createComposeRule()

    // "Message Alma", or "Hold to talk" where holding the field dictates.
    private fun placeholder() = rule.onNode(hasText("Message Alma") or hasText(HoldToTalk.Words.placeholder), useUnmergedTree = true)
    private fun optimize() = rule.onNodeWithContentDescription("Optimize prompt", useUnmergedTree = true)
    private fun field() = rule.onNode(hasSetTextAction())

    @Test fun typingFollowsTheText() {
        val app = AppModel()
        val model = ThreadModel.draft("typing", null, app, lazy = true)
        model.handle(ThreadEvent.local(
            "message_added",
            JsonValue.parse(
                """{"id":"u0","threadId":"typing","createdAt":"${Instant.now().minusSeconds(600)}","metadata":{},
                   "message":{"role":"user","parts":[{"type":"text","text":"hello","state":"done"}]}}""",
            )!!,
        ))
        model.handle(ThreadEvent.local("thread_generating", JsonValue.parse("""{"isGenerating":false}""")!!))
        rule.setContent {
            BackHandler(true) {}
            CompositionLocalProvider(LocalApp provides app) { ProvideGlass { ChatView(app, model) } }
        }
        rule.waitForIdle()
        placeholder().assertExists()
        optimize().assertDoesNotExist()

        field().performClick()
        rule.waitForIdle()
        field().performTextInput("h")
        rule.waitForIdle()
        placeholder().assertDoesNotExist()
        optimize().assertExists()

        // More letters change nothing the composer shows around the text.
        val before = ChatStats.composer
        for (c in "ello there") { field().performTextInput("$c"); rule.waitForIdle() }
        val bodies = ChatStats.composer - before
        println("COMPOSER typed 10 more keys: composer bodies=$bodies")
        assertTrue("the composer ran $bodies times for 10 keys", bodies <= 2)
        // A thread's draft is kept as it is typed (a new chat keeps none).
        if (model.draftId == null || model.thread != null) {
            rule.waitUntil(3_000) { ComposerDrafts.load(model.pairingId, model.threadId) == "hello there" }
        }

        // Taken out again: the placeholder is back, nothing to optimize.
        field().performTextReplacement("")
        rule.waitForIdle()
        placeholder().assertExists()
        optimize().assertDoesNotExist()

        // Spaces only: text in the field (no placeholder), nothing to send.
        field().performTextInput("  ")
        rule.waitForIdle()
        placeholder().assertDoesNotExist()
        optimize().assertDoesNotExist()
        field().performTextReplacement("")
        rule.waitForIdle()
        placeholder().assertExists()
    }
}
