package me.yetone.alma.personal

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** The Workspace tile names the folder only when the workspace's name doesn't (port of HerdrCardFolderTests.swift). */
class HerdrCardFolderTest {
    @Test fun folderIsNamedOnlyWhenTheWorkspaceDoesNot() {
        assertNull(HerdrChatMade.folder("/Users/me/workspace/projects/alma", "alma"))
        assertNull(HerdrChatMade.folder("/Users/me/workspace/projects/Alma/", "alma"))
        assertNull(HerdrChatMade.folder(null, "alma"))
        assertNull(HerdrChatMade.folder("", "alma"))
        assertEquals("alma-wt-chip-herdr", HerdrChatMade.folder("/Users/me/workspace/projects/alma-wt-chip-herdr", "alma"))
        assertEquals("~", HerdrChatMade.folder("/Users/me", "alma"))
        assertEquals("~", HerdrChatMade.folder("/home/me/", "alma"))
        assertEquals("/", HerdrChatMade.folder("/", "alma"))
    }
}
