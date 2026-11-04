package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** The Claude Code model picker, for sessions routed to another provider (Discord: caleas_). */
class HerdrAgentSettingsTest {
    private fun settings(json: String) = HerdrAgentSettings.from(JsonValue.parse(json))
    private fun names(s: HerdrAgentSettings) = s.modelChoices.map { it.name }
    private fun checked(s: HerdrAgentSettings) = s.modelChoices.filter { it.checked }.map { it.name }

    @Test fun aComputerThatSendsNoConfigShowsTheFourAliases() {
        val s = settings("""{"model":"claude-opus-5-5","effort":"high"}""")
        assertEquals(listOf("Fable", "Opus 5.5", "Sonnet", "Haiku"), names(s))
        assertEquals(listOf("Opus 5.5"), checked(s))
    }

    @Test fun anotherProvidersModelIsShownChecked() {
        val s = settings("""{"model":"glm-4.6"}""")
        assertEquals(listOf("Fable", "Opus", "Sonnet", "Haiku", "glm-4.6"), names(s))
        assertEquals(listOf("glm-4.6"), checked(s))
        assertEquals("glm-4.6", s.modelChoices.last().argument)
    }

    @Test fun aliasesAreNamedWithWhatTheyRun() {
        val s = settings("""{"model":"glm-4.6","models":{"aliases":{"sonnet":"glm-4.6","haiku":"glm-4.5-air"},"configured":["kimi-k2","GLM-4.6"]}}""")
        assertEquals(listOf("Fable", "Opus", "Sonnet → glm-4.6", "Haiku → glm-4.5-air", "kimi-k2"), names(s))
        assertEquals(listOf("Sonnet → glm-4.6"), checked(s))
        assertEquals("sonnet", s.modelChoices[2].argument)
        assertEquals("glm-4.6", s.modelChoices[2].assumed)
    }

    @Test fun aMappedAliasIsNotCheckedByItsFamilyName() {
        val s = settings("""{"model":"claude-sonnet-4-5","models":{"aliases":{"sonnet":"glm-4.6"}}}""")
        assertEquals(listOf("Sonnet 4.5"), checked(s))
    }

    @Test fun beforeAnyReplyTheStartModelIsInUse() {
        val s = settings("""{"model":null,"models":{"aliases":{},"configured":["deepseek-chat"],"default":"deepseek-chat"}}""")
        assertEquals(listOf("deepseek-chat"), checked(s))
    }

    @Test fun customModelIds() {
        assertEquals("glm-4.6", HerdrAgentSettings.customModel("  glm-4.6\n"))
        assertNull(HerdrAgentSettings.customModel("  "))
        assertNull(HerdrAgentSettings.customModel("glm 4.6"))
    }
}
