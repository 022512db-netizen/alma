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
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.longClick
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
import me.yetone.alma.support.L10n
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.time.Duration
import java.time.Instant

/** The chat list's "Recently Deleted" row, the page it opens (light, dark,
 *  Chinese), a row's menu, Delete Now's alert, and the empty page. */
@RunWith(AndroidJUnit4::class)
class RecentlyDeletedShotTest {
    @get:Rule val rule = createComposeRule()

    private val now = Instant.now()
    private fun t(id: String, title: String, minutesAgo: Long, ws: String? = null) = ChatThread.from(JsonValue.of(
        "id" to id, "title" to title, "workspaceId" to ws,
        "createdAt" to now.minusSeconds(minutesAgo * 60 + 3600).toString(), "updatedAt" to now.minusSeconds(minutesAgo * 60).toString(),
    ))!!
    private fun gone(id: String, title: String, daysAgo: Long): TrashedThread {
        val deleted = now.minus(Duration.ofDays(daysAgo)).minusSeconds(600)
        return TrashedThread(id, title, deleted, deleted.plus(TrashedThread.RETENTION), 8)
    }

    private val threads = listOf(
        t("t1", "Fix the release checksum mismatch", 2, "w1"),
        t("t2", "Plan the Tokyo trip", 9),
        t("t3", "Summarize the Q3 survey", 25, "w1"),
        t("t4", "Weekly grocery list", 130),
    )
    private val workspaces = listOf(Workspace("w1", "alma", "/Users/me/alma", false, false, false, null, 2))
    private val trash = listOf(
        gone("d1", "Draft the launch tweet", 0),
        gone("d2", "Why does the build cache miss?", 3),
        gone("d3", "旅行计划：京都三日", 12),
        gone("d4", "", 29),
    )

    private val dir: File
        get() = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("trash-shots")!!

    private fun save(name: String) {
        rule.mainClock.advanceTimeBy(1_000)
        rule.waitForIdle()
        Thread.sleep(900)
        val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
        File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    @Test fun listPageAndActions() {
        Defaults.set("home.personal", "false")
        Defaults.set("threads.layout", "recents")
        L10n.set(L10n.EN)
        val app = AppModel()
        app.devSeedThreads(threads, workspaces)
        app.devSeedTrash(trash)
        var dark by mutableStateOf(false)
        var round by mutableIntStateOf(0)
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark, LocalApp provides app) {
                ProvideGlass { key(round) { ThreadsView(app) } }
            }
        }
        // Always at the foot of the list, nothing deleted or not.
        rule.onNodeWithText("Recently Deleted").assertIsDisplayed()
        save("list-recents-light")
        Defaults.set("threads.layout", "projects")
        round++
        save("list-projects-light")
        Defaults.set("threads.layout", "recents")
        round++
        rule.waitForIdle()

        rule.onNodeWithText("Recently Deleted").performClick()
        rule.waitForIdle()
        rule.onNodeWithText("Draft the launch tweet").assertIsDisplayed()
        rule.onNodeWithText("30 days left").assertIsDisplayed()
        rule.onNodeWithText("1 day left").assertIsDisplayed()
        save("page-light")
        dark = true
        save("page-dark")
        dark = false
        L10n.set(L10n.ZH)
        save("page-zh")
        L10n.set(L10n.EN)
        rule.waitForIdle()

        // A tap asks: Restore or Delete Now; Delete Now asks again.
        rule.onNodeWithText("Why does the build cache miss?").performClick()
        rule.waitForIdle()
        rule.onNodeWithText("Restore").assertIsDisplayed()
        save("pick-light")
        rule.onNodeWithText("Delete Now").performClick()
        rule.waitForIdle()
        rule.onNodeWithText("Delete Now?").assertIsDisplayed()
        save("confirm-light")
        rule.onNodeWithText("Cancel").performClick()
        rule.waitForIdle()
        Thread.sleep(400)

        // A long press holds both; with no computer, Restore says why it couldn't.
        rule.onNodeWithText("Draft the launch tweet").performTouchInput { longClick() }
        rule.waitForIdle()
        save("menu-light")
        rule.onAllNodesWithText("Restore")[0].performClick()
        rule.waitForIdle()
        rule.onNodeWithText("Couldn't Restore the Chat").assertIsDisplayed()
        rule.onNodeWithText("OK").performClick()
        rule.waitForIdle()
        Thread.sleep(400)

        app.devSeedTrash(emptyList())
        rule.waitForIdle()
        rule.onNodeWithText("No Recently Deleted Chats").assertIsDisplayed()
        save("empty-light")
        L10n.set(L10n.SYSTEM)
    }
}
