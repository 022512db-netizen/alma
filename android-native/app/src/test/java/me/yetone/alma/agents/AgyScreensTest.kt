package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/** Real agy panes in desktop-native/internal/herdr/testdata/agy-screens (see
 *  its README), read as desktop reads them (prompt_agyscreens_test.go). */
class AgyScreensTest {
    private val dir: File = generateSequence(File("").absoluteFile) { it.parentFile }
        .map { File(it, "desktop-native/internal/herdr/testdata/agy-screens") }
        .first { it.isDirectory }

    private fun fixture(name: String) = File(dir, name).readText()

    /** X: @Orz_C, 2026-12-08: idle agy's answer ended in "1. … 2. …" and
     *  the phone showed the two items as choices to pick. */
    @Test
    fun idleAgyNumberedListIsNoQuestion() {
        for (name in listOf("report-2026-12-08-idle-list.txt", "idle-list.txt")) {
            val s = fixture(name)
            assertNull(name, PendingPrompt.parse(s))
            assertTrue(name, PendingPrompt.inputBoxShows(s))
            assertFalse(name, PendingPrompt.screenDialog(s))
            assertFalse(name, PendingPrompt.screenAsks(s))
        }
    }

    @Test
    fun agyApprovalAndQuestionStillRead() {
        val approval = fixture("approval.txt")
        val a = PendingPrompt.parse(approval)
        assertNotNull(a)
        assertEquals("Run this command?", a!!.question)
        assertEquals(
            listOf(
                "Yes, run command",
                "Yes, and always allow in this conversation for commands that start with 'date +%s > stamp.txt'",
                "Yes, and always allow for commands that start with 'date +%s > stamp.txt' (Persist to settings.json)",
                "No, cancel",
            ),
            a.options.map { it.label },
        )
        assertEquals(0, a.cursor)
        val question = fixture("question.txt")
        val q = PendingPrompt.parse(question)
        assertNotNull(q)
        assertEquals("Question 1/1: Do you prefer red or blue?", q!!.question)
        assertEquals(listOf("Red", "Blue", "Write-in..."), q.options.map { it.label })
        assertEquals(0, q.cursor)
        assertFalse(PendingPrompt.inputBoxShows(approval))
        assertFalse(PendingPrompt.inputBoxShows(question))
    }

    /** Discord: BigXiaXia, 2026-12-10: agy's multiple choice ticks a box
     *  with Space; Enter answers the question, so a pick skipped it. */
    @Test
    fun agyMultipleChoiceTicksWithSpace() {
        val p = PendingPrompt.parse(fixture("multi-question.txt"))
        assertNotNull(p)
        assertEquals("Question 1/2: Which fruits do you like?", p!!.question)
        assertEquals(listOf("Apple", "Banana", "Cherry", "Write-in..."), p.options.map { it.label })
        assertEquals(listOf(false, false, false, null), p.options.map { it.checked })
        assertEquals(0, p.cursor)
        assertTrue(p.spaceToggles)
        assertEquals("space", p.toggleKey)
        assertTrue(p.submitsByEnter)
        assertEquals("↑/↓ Navigate · → Next · space Toggle · enter Submit · esc Skip", p.hints)
        val q = PendingPrompt.parse(fixture("question.txt"))!!
        assertFalse(q.spaceToggles)
        assertEquals("enter", q.toggleKey)
        assertFalse(q.submitsByEnter)
    }

    @Test
    fun listAboveInputBoxIsTranscript() {
        val rule = "─".repeat(40)
        // A message sent as a list sits under a rule with a ">" before it, like a cursor.
        assertNull(PendingPrompt.parse(listOf("> 1. fix the build", "  2. ship it", "", "● Done.", "", rule, "> ", rule, "? for shortcuts").joinToString("\n")))
    }

    @Test
    fun listWithTextUnderItWantsAMenusMarks() {
        assertNull(PendingPrompt.parse(listOf("Steps:", "1. Build", "2. Test", "", "Both pass on CI.", "› Write tests for @filename", "  ⏎ send").joinToString("\n")))
        assertEquals(2, PendingPrompt.parse(listOf("Pick one:", "1. Build", "2. Test").joinToString("\n"))?.options?.size)
        assertEquals(2, PendingPrompt.parse(listOf("Pick one:", "1. Build", "2. Test", "", "Note.", "Enter to select · Esc to cancel").joinToString("\n"))?.options?.size)
    }
}
