package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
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

    @Test
    fun skippedBlocksAreNeverAskedAgainAndShowNoLine() {
        val text = "Fixed the flicker in the sidebar.\n\n我先确认了一下：只在流式输出结束时出现。\n\nAll tests pass now."
        val blocks = LiveChunks.blocks(text, false)
        val texts = blocks.filter { it.translate }.map { it.text }
        assertEquals(3, texts.size)
        val (none, failed) = LiveTranslator.take(
            texts,
            listOf("修好了侧边栏的闪烁。", null, null),
            listOf(false, true, false),
        )
        assertEquals(1, none)
        assertEquals(1, failed)
        // The Chinese block is in the skip set: never asked again, no translation.
        assertTrue(LiveTranslator.isSkipped(texts[1]))
        assertFalse(LiveTranslator.needsAsking(texts[1]))
        assertNull(LiveTranslator.got[texts[1]])
        // A failed one waits two minutes, then is asked again.
        assertFalse(LiveTranslator.needsAsking(texts[2]))
        assertTrue(LiveTranslator.needsAsking(texts[2], System.currentTimeMillis() + 121_000))
        // Bilingual: only the translated block has a line, no blank or placeholder for the skipped one.
        val got = texts.mapNotNull { t -> LiveTranslator.got[t]?.let { t to it } }.toMap()
        assertEquals("修好了侧边栏的闪烁。", LiveCompose.joined(blocks, got))
        // Translation: the skipped block stays as written.
        assertEquals(
            "修好了侧边栏的闪烁。\n\n我先确认了一下：只在流式输出结束时出现。\n\nAll tests pass now.",
            LiveCompose.replacing(text, blocks, got),
        )
    }

    @Test
    fun sameLanguageTurnsItOff() {
        assertTrue(LiveLang.same("ja", "ja"))
        assertFalse(LiveLang.same("auto", "zh-Hans"))
        assertFalse(LiveLang.same("en", "zh-Hans"))
        assertFalse(LiveTranslator.active(LiveMode.Bilingual, "zh-Hans", "zh-Hans"))
        assertFalse(LiveTranslator.active(LiveMode.Translation, "en", "en"))
        assertFalse(LiveTranslator.active(LiveMode.Original, "en", "ja"))
        assertTrue(LiveTranslator.active(LiveMode.Bilingual, "auto", "zh-Hans"))
        assertTrue(LiveTranslator.active(LiveMode.Translation, "en", "ja"))
    }

    @Test
    fun requestCarriesTheLanguages() {
        val body = LiveTranslator.request(listOf("Hello there."), "en", "ja")
        assertEquals(listOf("Hello there."), body["segments"]?.array?.map { it.string })
        assertEquals("en", body["source"]?.string)
        assertEquals("ja", body["target"]?.string)
        assertEquals("auto", LiveTranslator.request(listOf("x"), "auto", "zh-Hans")["source"]?.string)
    }

    @Test
    fun languageLists() {
        assertEquals(listOf("auto", "en", "zh-Hans", "zh-Hant", "ja", "ko", "es", "fr", "de"), LiveLang.sources.map { it.code })
        assertEquals(setOf("zh-Hans", "zh-Hant", "ja", "ko", "en", "fr", "de", "es"), LiveLang.targets.map { it.code }.toSet())
        assertEquals("日本語", LiveLang.name("ja"))
    }

    @Test
    fun modelLineSaysWhichModelAndWhere() {
        java.util.Locale.setDefault(java.util.Locale.US)
        val info = LiveModelInfo.from(JsonValue.parse("""{"model":"p1:auto/deepseek-v4.1-flash","from":"toolModel","label":"magpie:auto/deepseek-v4.1-flash"}"""))
        assertEquals("Using magpie:auto/deepseek-v4.1-flash, from the tool model", info.line)
        assertEquals("Using p:m, from the live translation model", LiveModelInfo("p:m", "liveTranslation", null).line)
        assertEquals("Using x, from the tool model (picked automatically)", LiveModelInfo("p:m", "toolModelAuto", "x").line)
        assertEquals("No model to translate with: set a tool model", LiveModelInfo(null, null, null).line)

        // The Chinese UI: the same keys, through the app's string table.
        val t = me.yetone.alma.support.L10n.Table().apply {
            for (f in listOf("zh-Hans.strings", "zh-Hans.android.strings")) load(File("src/main/assets/l10n/$f").readText())
        }
        val from = t.lookup("the tool model")!!
        assertEquals("工具模型", from)
        assertEquals("当前用：magpie:auto/deepseek-v4.1-flash（来自工具模型）", t.lookup("Using magpie:auto/deepseek-v4.1-flash, from $from"))
        assertEquals("当前用：p:m（来自实时翻译模型设置）", t.lookup("Using p:m, from ${t.lookup("the live translation model")}"))
        assertEquals("当前用：x（来自工具模型，自动选择）", t.lookup("Using x, from ${t.lookup("the tool model (picked automatically)")}"))
        assertEquals("没有可用的翻译模型：请先设置工具模型", t.lookup("No model to translate with: set a tool model"))
        assertEquals("源语言和目标语言相同，不会翻译", t.lookup("Source and target are the same language, so nothing is translated"))
    }
}
