package me.yetone.alma.networking

import me.yetone.alma.artifacts.HtmlPreview
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

/** The Mac sidebar's workspaces read from settings.ui.sidebarSpaces (Discord: EC). */
class SidebarSpaceTest {
    @Test
    fun readsWorkspacesAndSkipsOnesWithoutAnId() {
        val json = JsonValue.parse(
            """{"ui":{"sidebarSpaces":[{"id":"s1","name":"Work","projects":["w1","",3,"w2"]},{"name":"x"},{"id":"s3","projects":[]}]}}""",
        )
        val s = AppSettings.from(json).spaces
        assertEquals(listOf("s1", "s3"), s.map { it.id })
        assertEquals("Work", s[0].name)
        assertEquals(listOf("w1", "w2"), s[0].projects)
        assertEquals("", s[1].name)
        assertEquals(emptyList<SidebarSpace>(), AppSettings.from(null).spaces)
    }

    @Test
    fun desktopUserAgentDropsTheDevice() {
        val ua = "Mozilla/5.0 (Linux; Android 15; Pixel 9 Build/AP3A; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0 Mobile Safari/537.36"
        val d = HtmlPreview.desktopUserAgent(ua)
        assertEquals("Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0 Safari/537.36", d)
        assertFalse(d.contains("Android"))
    }
}
