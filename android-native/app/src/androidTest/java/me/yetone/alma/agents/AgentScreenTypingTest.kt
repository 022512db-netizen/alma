package me.yetone.alma.agents

import android.graphics.Bitmap
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.activity.compose.setContent
import androidx.compose.ui.test.performScrollTo
import androidx.test.core.app.ActivityScenario
import me.yetone.alma.app.MainActivity
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextReplacement
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** An agent's terminal screen takes typing straight into the pane, as a
 *  terminal app does: each keystroke goes as typed, Return sends and keeps
 *  the keyboard, Backspace with nothing typed is the pane's, and a strip
 *  key takes what was typed first. The stand-in Mac echoes what reached the
 *  pane the way a shell would ("❯ …" and "sent: …"). */
@RunWith(AndroidJUnit4::class)
class AgentScreenTypingTest {
    @get:Rule val rule = createEmptyComposeRule()

    private class Echo : Backend {
        val sent = mutableListOf<String>()
        var input = ""
        override val displayName = "test"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            val json = body?.let { JsonValue.parse(it) }
            val rpc = json?.get("method")?.string
            val params = json?.get("params")
            val out: JsonValue = synchronized(this) {
                when (rpc) {
                    "pane.send_text" -> input += params?.get("text")?.string ?: ""
                    "pane.send_keys" -> params?.get("keys")?.array?.forEach { k ->
                        when (val key = k.string) {
                            "backspace" -> input = input.dropLast(1)
                            "enter" -> { sent += input; input = "" }
                            null -> {}
                            else -> sent += "<$key>"
                        }
                    }
                }
                if (rpc == "pane.read") {
                    val lines = listOf("Do you want to proceed?") + sent.map { "sent: $it" } + "❯ $input"
                    // The cursor, for a reader that asks: after the input,
                    // as a shell leaves it.
                    val cursor = if (params?.get("cursor")?.bool == true) {
                        JsonValue.of("row" to lines.size - 1, "col" to 2 + TerminalCells.widthOfLine(input), "visible" to true)
                    } else JsonValue.Null
                    JsonValue.of("result" to JsonValue.of("read" to JsonValue.of("text" to lines.joinToString("\n"), "cursor" to cursor)))
                } else JsonValue.of("result" to JsonValue.Null)
            }
            return HttpResponse(200, mapOf("content-type" to "application/json"), out.encoded())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?) = throw IllegalStateException("offline")
        override suspend fun socket(path: String): BackendSocket = throw IllegalStateException("offline")
        override suspend fun shutdown() {}
    }

    private fun save(name: String) {
        rule.waitForIdle()
        Thread.sleep(700)
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("typing-shots")!!
        val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
        File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    private fun waitFor(echo: Echo, what: String, check: (Echo) -> Boolean) {
        try {
            rule.waitUntil(10_000) { synchronized(echo) { check(echo) } }
        } catch (e: Throwable) {
            throw AssertionError("$what — pane has sent=${echo.sent} input='${echo.input}'", e)
        }
    }

    @Test fun typingGoesStraightToThePane() {
        val echo = Echo()
        val app = AppModel()
        app.useBackendForTesting(echo)
        val pane = HerdrPane("p1", "w1", "t1", "/Users/me/alma", "shell", "zsh", AgentStatus.Idle, null, null)
        // In MainActivity, as the app runs: edge to edge and resized for the
        // keyboard, so the strip sits where it does on a phone.
        ActivityScenario.launch(MainActivity::class.java).use { scenario ->
            scenario.onActivity { a ->
                a.setContent {
                    CompositionLocalProvider(LocalApp provides app) {
                        val scope = rememberCoroutineScope()
                        val agents = remember { AgentsModel(echo, scope) }
                        AgentScreenView(agents, pane, focusInput = true)
                    }
                }
            }
            typing(echo)
        }
    }

    private fun typing(echo: Echo) {
        rule.waitUntil(10_000) { rule.onAllNodes(hasText("Do you want to proceed?", substring = true)).fetchSemanticsNodes().isNotEmpty() }
        // Arriving on the screen focuses the keyboard's way in; there is no
        // field to type into first.
        val keys = rule.onNode(hasSetTextAction())
        rule.waitUntil(5_000) { runCatching { keys.assertIsFocused() }.isSuccess }
        rule.onAllNodes(hasText("Type a command")).fetchSemanticsNodes().let { assertEquals(0, it.size) }

        keys.performTextInput("ls")
        keys.performTextInput(" -la")
        waitFor(echo, "typing goes as typed") { it.input == "ls -la" && it.sent.isEmpty() }
        // The terminal's cursor sits after what was typed (a figure space
        // drawn as a block where there is no character).
        rule.waitUntil(5_000) { rule.onAllNodes(hasText("❯ ls -la\u2007", substring = true)).fetchSemanticsNodes().isNotEmpty() }
        save("1-typed")

        // Return sends it, and the keyboard stays for the next command.
        keys.performImeAction()
        waitFor(echo, "Return sends") { it.sent == listOf("ls -la") && it.input == "" }
        keys.assertIsFocused()

        keys.performTextInput("pwd")
        waitFor(echo, "next command") { it.input == "pwd" }
        // The keys ride on the keyboard.
        rule.waitUntil(10_000) { rule.onAllNodes(hasContentDescription("esc")).fetchSemanticsNodes().isNotEmpty() }
        // A strip key takes what was typed, then goes.
        rule.onNodeWithContentDescription("esc").performClick()
        waitFor(echo, "strip key") { it.sent == listOf("ls -la", "<esc>") && it.input == "pwd" }

        // Backspace with nothing typed since the key is the pane's.
        keys.performTextReplacement("")
        waitFor(echo, "Backspace on nothing") { it.input == "pw" }
        keys.performTextInput("d -L")
        waitFor(echo, "typing after Backspace") { it.input == "pwd -L" }
        save("2-after-keys")

        // A symbol key types its symbol.
        rule.onNodeWithContentDescription("|").performScrollTo().performClick()
        waitFor(echo, "symbol key") { it.input == "pwd -L|" }

        // ⌃ tapped twice stays held: every letter is a chord until it is
        // tapped off.
        val ctrl = rule.onNodeWithContentDescription("Control")
        ctrl.performScrollTo()
        ctrl.performClick()
        ctrl.performClick()
        ctrl.assert(SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, "Locked"))
        keys.performTextInput("c")
        waitFor(echo, "locked ctrl, first") { it.sent.lastOrNull() == "<ctrl+c>" }
        keys.performTextInput("d")
        waitFor(echo, "locked ctrl, second") { it.sent.lastOrNull() == "<ctrl+d>" }
        save("3-ctrl-locked")
        ctrl.performClick()
        ctrl.assert(SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, "Off"))

        // A tap on the screen puts the keyboard away, the strip with it; the
        // corner button brings both back.
        rule.onNode(hasText("Do you want to proceed?", substring = true)).performClick()
        rule.waitUntil(10_000) { rule.onAllNodes(hasContentDescription("Show keyboard")).fetchSemanticsNodes().isNotEmpty() }
        rule.waitUntil(5_000) { rule.onAllNodes(hasContentDescription("esc")).fetchSemanticsNodes().isEmpty() }
        save("4-full-screen")
        rule.onNodeWithContentDescription("Show keyboard").performClick()
        rule.waitUntil(10_000) { rule.onAllNodes(hasContentDescription("esc")).fetchSemanticsNodes().isNotEmpty() }
        save("5-back")
    }
}
