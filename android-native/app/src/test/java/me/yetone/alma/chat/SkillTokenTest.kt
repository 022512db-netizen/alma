package me.yetone.alma.chat

import me.yetone.alma.chat.MessageText.Segment
import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test

/**
 * A skill picked with `/` in the desktop composer rides in the text as
 * `<name>`, named in `metadata.slashSelectedSkills`; the bubble shows a
 * skill chip there, not the raw tag (segmentUserText in
 * src/lib/references/userText.ts).
 */
class SkillTokenTest {
    @Test fun aPickedSkillTokenBecomesASkillSegment() {
        val p = MessageText.parse("<pdf> summarize this file", setOf("pdf"))
        assertEquals(listOf(Segment.Skill("pdf"), Segment.Text(" summarize this file")), p.segments)
        assertEquals("pdf summarize this file", p.plain)
    }

    @Test fun onlyNamedSkillsCount() {
        val p = MessageText.parse("<pdf> use a <div> here and <xlsx>", setOf("pdf"))
        assertEquals(listOf(Segment.Skill("pdf"), Segment.Text(" use a <div> here and <xlsx>")), p.segments)
        // No metadata: every tag stays text.
        assertEquals(listOf(Segment.Text("<pdf> hi")), MessageText.parse("<pdf> hi").segments)
    }

    @Test fun skillsAndMentionsInterleave() {
        val text = "<docx> rewrite @[notes.md](alma://file/notes.md) then <pdf>"
        val p = MessageText.parse(text, setOf("docx", "pdf"))
        assertEquals(
            listOf(
                Segment.Skill("docx"),
                Segment.Text(" rewrite "),
                Segment.Ref("notes.md", "alma://file/notes.md"),
                Segment.Text(" then "),
                Segment.Skill("pdf"),
            ),
            p.segments,
        )
    }

    @Test fun aSkillOnItsOwnIsNotEmpty() {
        val p = MessageText.parse("<frontend-design>", setOf("frontend-design"))
        assertEquals(listOf(Segment.Skill("frontend-design")), p.segments)
        assertFalse(p.isEmpty)
    }

    @Test fun theCacheKeepsSkillSetsApart() {
        assertEquals(listOf(Segment.Text("<pdf> x")), MessageText.cached("<pdf> x").segments)
        assertEquals(listOf(Segment.Skill("pdf"), Segment.Text(" x")), MessageText.cached("<pdf> x", setOf("pdf")).segments)
    }

    @Test fun metadataNamesTheSkills() {
        val meta = MessageMetadata(JsonValue.parse("""{"slashSelectedSkills":[{"id":"s1","name":"pdf"},{"id":"s2","name":""},{"id":"s3"}]}""")!!)
        assertEquals(setOf("pdf"), meta.slashSelectedSkills)
        assertEquals(emptySet<String>(), MessageMetadata().slashSelectedSkills)
    }
}
