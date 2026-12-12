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
}
