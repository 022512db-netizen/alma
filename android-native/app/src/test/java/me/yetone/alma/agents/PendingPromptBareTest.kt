package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/** Lists drawn without numbers: pi's /model and its extensions' selects,
 *  Claude Code's own dialogs. The same cases as desktop-native's
 *  internal/herdr/prompt_pimodel_test.go and iOS's PendingPromptTests. */
class PendingPromptBareTest {
    private val dir: File = generateSequence(File("").absoluteFile) { it.parentFile }
        .map { File(it, "desktop-native/internal/herdr/testdata/pi-model-screens") }
        .first { it.isDirectory }

    private val summaryOverModels = """
  1. 桌面 v0.4.1707 已发布
  2. iOS 1.69 已上传
 Model: qoder/qmodel_38max
────────────────────────────────────────────────────────────────────

Only showing models from configured providers. Use /login to add
providers.

>

→ ✓ qoder/qmodel_38max (Qwen3.8-Max · Qoder) [magpie]
    auto/gemini-4-neon (Gemini 4 Neon · routing group) [magpie] ·
default
    claude-fable-5 [anthropic]
  ✓ claude-haiku-4-5 [anthropic]
  (1/762)

  Model Name: Qwen3.8-Max · Qoder

  Enter to select · Ctrl+S to set as default · Escape/Ctrl+C to
cancel
────────────────────────────────────────────────────────────────────
~/workspace/projects/alma (desktop-native-mygo)
""".trimStart('\n')

    @Test
    fun piModelUnderANumberedReply() {
        val p = PendingPrompt.parse(summaryOverModels)
        assertNotNull(p)
        p!!
        assertTrue(p.bare)
        assertTrue(p.cancel)
        assertEquals(0, p.cursor)
        assertEquals("Only showing models from configured providers. Use /login to add providers.", p.question)
        assertNull(p.context)
        assertEquals(
            listOf(
                "qoder/qmodel_38max (Qwen3.8-Max · Qoder) [magpie] ✓",
                "auto/gemini-4-neon (Gemini 4 Neon · routing group) [magpie] · default",
                "claude-fable-5 [anthropic]",
                "claude-haiku-4-5 [anthropic] ✓",
            ),
            p.options.map { it.label },
        )
        assertEquals(2, p.steps(p.row(2)))
        assertTrue(PendingPrompt.screenAsks(summaryOverModels))
    }

    /** omp 19.4.8's /switch sheet as tmux drew it (X: @Orz_C), the same
     *  cases as desktop-native's prompt_ompswitch_test.go. */
    @Test
    fun ompSwitchSheetCaptured() {
        val ompDir = File(dir.parentFile, "omp-switch-screens")
        val all = listOf(
            "anthropic/claude-haiku-5-5",
            "openai/gpt-5.6-sol",
            "anthropic/claude-opus-5-5 ✓",
            "anthropic/claude-sonnet-5-5",
            "anthropic/claude-fable-5-2",
            "anthropic/claude-mythos-5-2",
        )
        val query = listOf(
            "anthropic/claude-sonnet-5-5",
            "anthropic/claude-sonnet-5",
            "anthropic/claude-sonnet-4-6",
            "anthropic/claude-sonnet-4-5-20250929",
            "anthropic/claude-sonnet-4-5",
        )
        for ((name, cursor, want) in listOf(
            Triple("cursor-on-current.txt", 2, all),
            Triple("cursor-on-recent.txt", 0, all),
            Triple("narrow.txt", 0, all),
            Triple("query.txt", 0, query),
        )) {
            val screen = File(ompDir, name).readText()
            assertTrue(name, PendingPrompt.screenDialog(screen))
            assertTrue(name, PendingPrompt.screenAsks(screen))
            val p = PendingPrompt.parse(screen)
            assertNotNull(name, p)
            p!!
            assertTrue(name, p.bare)
            assertTrue(name, p.cancel)
            assertEquals(name, cursor, p.cursor)
            assertEquals(name, "Switch Model", p.question)
            assertEquals(name, want, p.options.map { it.label })
            // The rule between the recent models and the rest is no row to
            // omp's cursor: ↑/↓ go by the models alone.
            assertEquals(name, 3 - cursor, p.steps(p.row(3)))
        }
        // The sheet closed, its rows above the input box, is no question.
        val closed = File(ompDir, "query.txt").readText().trimEnd('\n').split("\n") + listOf("", "─────", " > ", "─────")
        assertNull(PendingPrompt.ompSwitchSheet(closed))
    }

    @Test
    fun piModelCaptured() {
        for ((name, cursor) in listOf("cursor-on-current.txt" to 0, "cursor-moved.txt" to 2)) {
            val screen = File(dir, name).readText()
            val p = PendingPrompt.parse(screen)
            assertNotNull(name, p)
            p!!
            assertTrue(name, p.bare)
            assertEquals(name, 10, p.options.size)
            assertEquals(name, cursor, p.cursor)
            assertEquals(name, "auto/gemini-4-neon (Gemini 4 Neon · routing group) [magpie] · default ✓", p.options[0].label)
            assertEquals(name, "claude-fable-5-1 [anthropic]", p.options[2].label)
            assertTrue(name, PendingPrompt.screenAsks(screen))
        }
    }

    @Test
    fun claudeDialogWithoutNumbers() {
        val screen = """
────────────────────────────────────────────────────────────────────
 Teach auto mode about your environment?

 ❯ Continue
   Not now

 Enter to continue · Esc to cancel
""".trimStart('\n')
        val p = PendingPrompt.parse(screen)
        assertNotNull(p)
        assertEquals("Teach auto mode about your environment?", p!!.question)
        assertEquals(listOf("Continue", "Not now"), p.options.map { it.label })
        assertEquals(0, p.cursor)
        assertTrue(p.bare)
        assertTrue(p.cancel)
    }

    @Test
    fun idleComposerAsksNothing() {
        // A numbered list in the reply, the input box under it, its footer
        // saying esc (agy's): no question.
        val screen = """
  1. Ship the fix
  2. Reply on Discord

────────────────────────────────────────────────────────────────────
> 
────────────────────────────────────────────────────────────────────
  esc to cancel
""".trimStart('\n')
        assertFalse(PendingPrompt.screenAsks(screen))
        // Words in brackets on a status line are no dialog's keys.
        assertFalse(PendingPrompt.screenDialog("⠋ Thinking... (Enter/Esc to cancel)\n"))
    }

    @Test
    fun agyWorkingSentMessageIsNoList() {
        // agy at work that herdr calls blocked (X: @Orz_C): the message sent
        // last over its input box and the lines after it are no list.
        val rule = "─".repeat(60)
        val talk = listOf(
            "> 测试12345， 忽略这条消息",
            "  ● [09:07:48] cron (28 */2 * * *) running",
            "  ● [09:07:48] cron (every 30 minutes) running",
            "",
            "⣿ Working...",
        )
        assertNull(PendingPrompt.parse((talk + listOf(rule, ">", rule, "esc to cancel     auto · Gemini 4 Neon")).joinToString("\n")))
        assertNull(PendingPrompt.parse((talk + listOf(rule, "> ", "$rule esc to cancel")).joinToString("\n")))
        val dialog = talk.take(3) + listOf(rule, " Allow this?", " → Yes", "   No", "", " enter select · esc cancel")
        assertEquals(2, PendingPrompt.parse(dialog.joinToString("\n"))?.options?.size)
    }

    @Test
    fun agyTaskPanelUnderInputBoxIsNoDialog() {
        // agy 1.5.25 with background tasks draws them in a panel between its
        // input box and the footer (X: @Orz_C, cron tasks running).
        val rule = "─".repeat(120)
        val screen = listOf(
            "> 测试12345，忽略这条消息",
            "  ● [09:07:48] cron (every 30 minutes) running",
            "⣿ Working...",
            rule, ">", rule,
            "  ● [22:47:17] sleep 40 running",
            "  ● [09:07:48] cron (every 30 minutes) running",
            rule,
            "esc to cancel                    auto · Gemini 4 Neon · high · 2 task(s) · /tasks",
        ).joinToString("\n")
        assertFalse(PendingPrompt.screenDialog(screen))
        assertNull(PendingPrompt.parse(screen))
        val dialog = listOf("⣿ Working...", rule, " Allow this?", " → Yes", "   No", rule, "  ● [22:47:17] sleep 40 running", rule, " enter select · esc cancel")
        assertTrue(PendingPrompt.screenDialog(dialog.joinToString("\n")))
    }
}
