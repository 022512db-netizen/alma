package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** Discord (fan): the `/` list had no plugin commands. As on iOS (PluginCommandInfoTests). */
class PluginCommandInfoTest {
    @Test fun oneWithNoTitleIsNamedByItsId() {
        val c = PluginCommandInfo.from(JsonValue.of("id" to "codex.login", "pluginId" to "codex"))!!
        assertEquals("codex.login", c.name)
        assertNull(c.subtitle)
    }

    @Test fun theDescriptionIsTheSubtitleAndTheTitleStandsIn() {
        assertEquals("Reads quotas", PluginCommandInfo.from(JsonValue.of("id" to "a.b", "title" to "Quotas", "description" to "Reads quotas"))!!.subtitle)
        assertEquals("Quotas", PluginCommandInfo.from(JsonValue.of("id" to "a.b", "title" to "Quotas"))!!.subtitle)
    }

    @Test fun oneWithNoIdIsLeftOut() {
        assertNull(PluginCommandInfo.from(JsonValue.of("title" to "Quotas")))
        assertNull(PluginCommandInfo.from(JsonValue.of("id" to "")))
    }
}
