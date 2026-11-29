package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/** The block cutting matches src/lib/liveTranslateChunks.ts on the shared
 *  golden file: the computer caches translations by block text, so a block
 *  cut differently here would be paid for twice. */
class LiveTranslateTest {
    @Test
    fun goldenBlocks() {
        val file = generateSequence(File("").absoluteFile) { it.parentFile }
            .map { File(it, "src/lib/__fixtures__/live-translate-chunks.json") }
            .first { it.exists() }
        val cases = JsonValue.parse(file.readText())!!.array!!
        assertTrue(cases.size > 10)
        for (c in cases) {
            val name = c["name"]?.string ?: "?"
            val got = LiveChunks.blocks(c["source"]!!.string!!, c["streaming"]?.bool ?: false)
            val want = c["blocks"]!!.array!!
            assertEquals("$name: ${got.map { it.text }}", want.size, got.size)
            for ((g, w) in got.zip(want)) {
                assertEquals(name, w["text"]?.string, g.text)
                assertEquals(name, w["done"]?.bool, g.done)
                assertEquals(name, w["translate"]?.bool, g.translate)
            }
        }
    }

    @Test
    fun translationTakesEachBlocksPlace() {
        val text = "First line.\n\n- item one\n- item two"
        val blocks = LiveChunks.blocks(text, false)
        val got = mapOf("First line." to "第一行。", "- item two" to "- 第二项")
        assertEquals("第一行。\n\n- item one\n- 第二项", LiveCompose.replacing(text, blocks, got))
        assertEquals("第一行。\n\n- 第二项", LiveCompose.joined(blocks, got))
    }
}
