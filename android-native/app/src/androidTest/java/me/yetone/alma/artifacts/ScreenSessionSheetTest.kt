package me.yetone.alma.artifacts

import android.graphics.Bitmap
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.support.JsonValue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** The full page's "…" opens the Session sheet (Yosei's 会话, 2026-12-07):
 *  the computer, the round buttons, the Mac's menu bar and Dock, touch and
 *  games; Games: Keys puts the D-pad over the picture, Disconnect closes. */
@RunWith(AndroidJUnit4::class)
class ScreenSessionSheetTest {
    @get:Rule val rule = createComposeRule()

    private fun shot(name: String) {
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("screen-session-shots")!!
        // The sheet is a window of its own: the device's picture holds both.
        rule.waitForIdle()
        val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
        File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    @Test fun sessionSheetAndGameKeys() {
        ScreenGameMode.choose(ScreenGameMode.Off)
        val app = AppModel()
        val live = ScreenLiveModel(app)
        live.debugReceive(JsonValue.of(
            "type" to "status", "bound" to true, "width" to 1512, "height" to 982, "windows" to true,
            "macChrome" to JsonValue.of("menuBar" to true, "dock" to false),
        ))
        live.debugFrame(androidx.compose.ui.graphics.ImageBitmap(1512, 982))
        var closed = false
        rule.setContent {
            CompositionLocalProvider(LocalApp provides app) {
                Box(Modifier.fillMaxSize()) { ScreenFullView(live) { closed = true } }
            }
        }
        rule.waitForIdle()
        // Flat, the bar waits behind its handle.
        if (rule.onAllNodes(androidx.compose.ui.test.hasTestTag("screen.more")).fetchSemanticsNodes().isEmpty()) {
            live.fullBarShown = true
            rule.waitForIdle()
        }
        rule.onNodeWithTag("screen.more").performClick()
        rule.waitForIdle()
        for (tag in listOf("screen.session.computer", "screen.session.mic", "screen.session.settings", "screen.session.disconnect",
            "screen.session.menuBar", "screen.session.dock", "screen.session.touch")) {
            rule.onNodeWithTag(tag, useUnmergedTree = true).assertExists()
        }
        shot("session")
        rule.onNodeWithTag("screen.session.games", useUnmergedTree = true).performScrollTo()
        rule.onNode(hasText("Keys")).performClick()
        rule.waitForIdle()
        check(ScreenGameMode.current == ScreenGameMode.Keys) { "Games: Keys not chosen" }
        shot("session-games")
        rule.onNode(hasText("Done")).performClick()
        rule.waitForIdle()
        live.fullBarShown = false
        rule.waitForIdle()
        rule.onNodeWithTag("screen.game.dpad").assertExists()
        rule.onNodeWithTag("screen.game.space").assertExists()
        shot("game-keys")

        // Back off, then Disconnect.
        live.fullBarShown = true
        rule.waitForIdle()
        rule.onNodeWithTag("screen.more").performClick()
        rule.waitForIdle()
        rule.onNodeWithTag("screen.session.games", useUnmergedTree = true).performScrollTo()
        rule.onNode(hasText("Off")).performClick()
        rule.onNodeWithTag("screen.session.disconnect", useUnmergedTree = true).performScrollTo().performClick()
        rule.waitForIdle()
        check(closed) { "Disconnect didn't close the page" }
        check(ScreenGameMode.current == ScreenGameMode.Off)
    }

    @Test fun dpadKeysByLean() {
        check(ScreenHeldKeys.dpadKeys(0f, -30f, 10f, false) == setOf("up"))
        check(ScreenHeldKeys.dpadKeys(30f, 30f, 10f, false) == setOf("right", "down"))
        check(ScreenHeldKeys.dpadKeys(-30f, 0f, 10f, true) == setOf("a"))
        check(ScreenHeldKeys.dpadKeys(3f, 3f, 10f, false).isEmpty())
        val sent = mutableListOf<String>()
        val held = ScreenHeldKeys { k, d -> sent.add("$k${if (d) "↓" else "↑"}") }
        held.set("dpad", setOf("up"))
        held.set("stick", setOf("up", "left"))
        held.set("dpad", emptySet())
        held.releaseAll()
        check(sent == listOf("up↓", "left↓", "up↑", "left↑") || sent == listOf("up↓", "left↓", "left↑", "up↑")) { "$sent" }
    }
}
