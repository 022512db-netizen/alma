package me.yetone.alma.chat

import android.content.Intent
import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.Theme
import me.yetone.alma.personal.LocalPersonalChat
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.JsonValue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** The conversation composer's microphone (and the pill it opens), and the
 *  live step under Alma's bubbles while her turn runs — to look at by eye. */
@RunWith(AndroidJUnit4::class)
class VoiceAndLiveStepShotTest {
    @get:Rule val rule = createComposeRule()

    private val dir: File
        get() = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("voice-shots")!!

    private fun shot(name: String) {
        rule.mainClock.advanceTimeBy(600)
        val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
        File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    private fun composer(personal: Boolean, name: String) {
        DevFlags.load(Intent().putExtra("ALMA_DEV_DICTATION_SAMPLE", "1"))
        rule.mainClock.autoAdvance = false
        val app = AppModel()
        val model = ThreadModel.draft("draft-shot", null, app, lazy = true)
        rule.setContent {
            CompositionLocalProvider(LocalApp provides app, LocalPersonalChat provides personal) {
                Column(Modifier.fillMaxWidth().background(Theme.Personal.page).padding(vertical = 24.dp)) {
                    ComposerView(model)
                }
            }
        }
        shot("$name-empty")
        rule.onNodeWithContentDescription("Dictate").performClick()
        rule.mainClock.advanceTimeBy(2500)
        shot("$name-dictating")
    }

    @Test fun conversationComposer() = composer(personal = false, name = "composer")

    @Test fun almaComposer() = composer(personal = true, name = "alma-composer")

    @Test fun almaLiveStep() {
        rule.mainClock.autoAdvance = false
        val running = ChatMessage.from(
            JsonValue.parse(
                """{"id":"a1","threadId":"t1","createdAt":"2026-11-21T08:00:00Z","metadata":{},
                   "message":{"role":"assistant","parts":[
                     {"type":"reasoning","text":"Plan it","state":"done"},
                     {"type":"text","text":"好，我派给 Claude Code 去改。","state":"done"},
                     {"type":"tool-Bash","toolCallId":"c1","state":"input-available",
                      "input":{"command":"pnpm test","description":"Run the unit tests"}}
                   ]}}""",
            ),
        )!!
        val thinking = ChatMessage.from(
            JsonValue.parse(
                """{"id":"a2","threadId":"t1","createdAt":"2026-11-21T08:00:00Z","metadata":{},
                   "message":{"role":"assistant","parts":[{"type":"reasoning","text":"…","state":"streaming"}]}}""",
            ),
        )!!
        var which by mutableStateOf(running)
        rule.setContent {
            CompositionLocalProvider(LocalPersonalChat provides true) {
                Column(
                    Modifier.fillMaxWidth().background(Theme.Personal.page).padding(vertical = 24.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    MessageRow(which, isLast = true, generating = true)
                    PersonalLiveStepRow(listOf(which), generating = true, Modifier.padding(horizontal = Theme.Spacing.gutter))
                }
            }
        }
        shot("alma-live-tool")
        which = thinking
        shot("alma-live-thinking")
    }
}
