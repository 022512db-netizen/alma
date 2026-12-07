package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test

/** A herdr workspace's more folders come in the snapshot as `extra_dirs`
 *  (electron/herdr/workspace-dirs.ts); absent when it has none. */
class HerdrExtraDirsTest {
    @Test fun extraDirsAreRead() {
        val snap = HerdrSnapshot.from(
            JsonValue.parse(
                """{"workspaces":[
                  {"workspace_id":"w1","label":"api","tab_count":1,"extra_dirs":["/work/web","","/work/lib",3]},
                  {"workspace_id":"w2","label":"docs","tab_count":0}
                ]}""",
            )!!,
        )
        assertEquals(listOf("/work/web", "/work/lib"), snap.workspaces[0].extraDirs)
        assertEquals(emptyList<String>(), snap.workspaces[1].extraDirs)
    }

    @Test fun aFoldedWorkspaceKeepsItsLeadsFolders() {
        val snap = HerdrSnapshot.from(
            JsonValue.parse(
                """{"workspaces":[
                  {"workspace_id":"w1","label":"alma","tab_count":2},
                  {"workspace_id":"hc:a","label":"alma","tab_count":3,"extra_dirs":["~/alma-web"]}
                ]}""",
            )!!,
        )
        assertEquals(1, snap.workspaces.size)
        assertEquals("hc:a", snap.workspaces[0].id)
        assertEquals(listOf("~/alma-web"), snap.workspaces[0].extraDirs)
    }

    @Test fun scopedKeepsTheFolders() {
        val ws = HerdrWorkspace("w1", "api", 1, extraDirs = listOf("/a"))
        assertEquals(listOf("/a"), ws.scoped("mac2").extraDirs)
        assertEquals(listOf("/a"), ws.scoped("mac2").local.extraDirs)
    }
}
