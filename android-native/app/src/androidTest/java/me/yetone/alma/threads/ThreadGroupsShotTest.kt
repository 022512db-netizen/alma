package me.yetone.alma.threads

import android.graphics.Bitmap
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.chat.ChatThread
import me.yetone.alma.chat.Workspace
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.ProvideGlass
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.time.Instant

/** The computer's thread groups in the chat list and the project cards,
 *  light and dark; a tap on a group's heading folds its chats (Discord: Daniel). */
@RunWith(AndroidJUnit4::class)
class ThreadGroupsShotTest {
    @get:Rule val rule = createComposeRule()

    private val now = Instant.now()
    private fun t(id: String, title: String, minutesAgo: Long, ws: String? = null, group: String? = null) = ChatThread.from(JsonValue.of(
        "id" to id, "title" to title, "workspaceId" to ws,
        "createdAt" to now.minusSeconds(minutesAgo * 60 + 3600).toString(), "updatedAt" to now.minusSeconds(minutesAgo * 60).toString(),
        "metadata" to if (group != null) mapOf("threadGroup" to mapOf("id" to group, "name" to group)) else emptyMap<String, Any?>(),
    ))!!

    private val threads = listOf(
        t("c1", "Fix the iOS archive on CI", 1, "w1"),
        t("c2", "Why is Friday's TestFlight build missing", 18, "w1", "Release 1.70"),
        t("c3", "Landing page hero copy", 52, "w2"),
        t("c4", "Weekend trip to Hakone", 95, group = "Travel"),
        t("c5", "Settings redesign review", 160, "w1"),
        t("c6", "Flaky UI tests on the Mac mini", 300, "w1", "Release 1.70"),
        t("c7", "Pricing table for the docs", 1560, "w2"),
        t("c9", "Tax receipts for October", 4440, group = "Travel"),
    )
    private val workspaces = listOf(
        Workspace("w1", "alma", "/Users/me/alma", false, false, false, null, 4),
        Workspace("w2", "website", "/Users/me/website", false, false, false, null, 2),
    )

    private val dir: File
        get() = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("threadgroups-shots")!!

    private fun save(name: String) {
        rule.mainClock.advanceTimeBy(1_000)
        rule.waitForIdle()
        Thread.sleep(900)
        val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
        File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    @Test fun groupsInTheList() {
        Defaults.set("home.personal", "false")
        Defaults.set("threads.layout", "recents")
        Defaults.setStringList("threads.collapsedProjects", emptyList())
        val app = AppModel()
        app.devSeedThreads(threads, workspaces)
        var dark by mutableStateOf(false)
        var round by mutableIntStateOf(0)
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark, LocalApp provides app) {
                ProvideGlass { key(round) { ThreadsView(app) } }
            }
        }
        for (layout in listOf("recents", "projects")) {
            for (scheme in listOf("light", "dark")) {
                Defaults.set("threads.layout", layout)
                dark = scheme == "dark"
                round++
                save("groups-$layout-$scheme")
                rule.onAllNodesWithText("Release 1.70")[0].assertIsDisplayed()
                rule.onAllNodesWithText("Travel")[0].assertIsDisplayed()
            }
        }
        // A tap on the heading folds the group's chats; another brings them back.
        dark = false
        Defaults.set("threads.layout", "recents")
        round++
        rule.waitForIdle()
        rule.onNodeWithText("Travel").performClick()
        rule.waitForIdle()
        assertEquals(0, rule.onAllNodesWithText("Weekend trip to Hakone").fetchSemanticsNodes().size)
        save("groups-recents-folded")
        rule.onNodeWithText("Travel").performClick()
        rule.waitForIdle()
        rule.onNodeWithText("Weekend trip to Hakone").assertIsDisplayed()
        Defaults.setStringList("threads.collapsedProjects", emptyList())
    }
}
