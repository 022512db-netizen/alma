package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test

/**
 * X (@Orz_C): three Magpie routing groups with no name of their own were
 * listed as " · routing group" and the picker showed three identical rows.
 * A blank or source-only name shows the model id in its place.
 */
class ModelNameTest {
    private fun model(id: String, name: String?) = ModelInfo.from(
        JsonValue.parse(
            if (name == null) """{"providerId":"magpie","id":"$id"}"""
            else """{"providerId":"magpie","id":"$id","name":"$name"}""",
        ),
    )!!

    @Test fun namelessGroupsShowTheirIds() {
        val names = listOf(
            model("group/fast", " · routing group"),
            model("group/cheap", "· routing group"),
            model("auto/deepseek-flash", " · routing group"),
        ).map { it.name }
        assertEquals(listOf("fast · routing group", "cheap · routing group", "deepseek-flash · routing group"), names)
        assertEquals(3, names.toSet().size)
    }

    @Test fun namedModelsStayAsListed() {
        assertEquals("DeepSeek V4 Pro · OpenCode Go", model("opencode-go/deepseek-v4-pro", "DeepSeek V4 Pro · OpenCode Go").name)
        assertEquals("Fast · routing group", model("group/fast", "Fast · routing group").name)
    }

    @Test fun blankNameIsTheId() {
        assertEquals("m", model("m", "").name)
        assertEquals("m", model("m", "   ").name)
        assertEquals("m", model("m", null).name)
        assertEquals("group/fast", model("group/fast", " · ").name)
        assertEquals("opencode-go/x · OpenCode Go", model("opencode-go/x", " · OpenCode Go").name)
    }

    // X (@iamforu_): the picker cut a Magpie model's "· <source>" off its
    // one line, and models of one name from different vendors read alike.
    private fun model(id: String, name: String, provider: String) = ModelInfo.from(
        JsonValue.of("providerId" to provider, "id" to id, "name" to name),
    )!!

    @Test fun pickerPutsTheSourceOnItsOwnLine() {
        val m = model("opencode-go/deepseek-v4-pro", "DeepSeek V4 Pro · OpenCode Go", "magpie")
        val text = ModelRowText.of(m, ModelRowText.sharedNames(listOf(m)))
        assertEquals("DeepSeek V4 Pro", text.title)
        assertEquals("OpenCode Go", text.detail)
    }

    @Test fun pickerTellsSameNamedModelsApartByID() {
        val a = model("openai/gpt-5", "GPT-5", "magpie")
        val b = model("azure/gpt-5", "GPT-5", "magpie")
        val other = model("gpt-5", "GPT-5", "openai")
        val lone = model("anthropic/claude-sonnet-4.5", "Claude Sonnet 4.5", "magpie")
        val shared = ModelRowText.sharedNames(listOf(a, b, other, lone))
        assertEquals("openai/gpt-5", ModelRowText.of(a, shared).detail)
        assertEquals("azure/gpt-5", ModelRowText.of(b, shared).detail)
        // Another provider's model of that name is not a twin: its section says which.
        assertNull(ModelRowText.of(other, shared).detail)
        assertNull(ModelRowText.of(lone, shared).detail)
        // A shared "<name> · <source>" keeps the source and adds the id.
        val c = model("x/ds", "DeepSeek · Router", "magpie")
        val d = model("y/ds", "DeepSeek · Router", "magpie")
        val both = ModelRowText.sharedNames(listOf(c, d))
        assertEquals(ModelRowText("DeepSeek", "Router · x/ds"), ModelRowText.of(c, both))
    }
}
