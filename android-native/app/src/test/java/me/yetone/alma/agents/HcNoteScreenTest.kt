package me.yetone.alma.agents

import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/** A HERDR Core note typed into a lead Claude carries a child's last lines:
 *  its numbered choice and "Esc to cancel" are the child's, not a dialog on
 *  this screen (X: @Orz_C). desktop-native's prompt_hc_test.go. */
class HcNoteScreenTest {
    private val screen = """
⏺ Started t7 on the build.

❯ <hc>t7 build exited (exit 0). Last lines:
  Do you want to proceed?
  ❯ 1. Yes
    2. No
  Esc to cancel
  Read: hc read t7</hc>
────────────────────────────────────────
❯ 
────────────────────────────────────────
""".trimStart('\n')

    @Test
    fun hcNoteIsNoDialog() {
        assertFalse(PendingPrompt.screenDialog(screen))
        assertNull(PendingPrompt.parse(screen))
        val unmarked = screen.replace("<hc>", "").replace("</hc>", "")
        // Over the input box it is the transcript's, marks or not: a dialog
        // takes the input box's place (X: @Orz_C, agy's answer ending in a list).
        assertFalse("a list above the input box is no dialog", PendingPrompt.screenAsks(unmarked))
        // In the input box's place, without the marks, it is a dialog: the
        // test reads what it means to.
        val rule = "─".repeat(40)
        val box = "$rule\n❯ \n$rule\n"
        assertTrue(unmarked.endsWith(box))
        val bare = unmarked.removeSuffix(box)
        assertTrue("without the marks it is a dialog", PendingPrompt.screenAsks(bare))
    }

    @Test
    fun hcNoteCutOff() {
        val cut = "❯ <hc from=\"t6k\">pick one:\n  1. Yes\n  2. No\n  Enter to confirm\n────────────────\n❯ \n────────────────\n"
        assertFalse(PendingPrompt.screenAsks(cut))
    }

    @Test
    fun dialogUnderAnHcMessageIsRead() {
        val file = generateSequence(File("").absoluteFile) { it.parentFile }
            .map { File(it, "desktop-native/internal/herdr/testdata/ask-screens/cjk-56x47-core.ansi") }
            .first { it.isFile }
        val plain = ANSIText.strip(file.readText())
        assertTrue(PendingPrompt.screenDialog(plain))
        val p = PendingPrompt.parse(plain)
        assertNotNull(p)
        assertTrue(p!!.options.size >= 4)
        assertTrue(p.options[0].label.startsWith("Android"))
    }
}
