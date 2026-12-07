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
        val bare = screen.replace("<hc>", "").replace("</hc>", "")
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
