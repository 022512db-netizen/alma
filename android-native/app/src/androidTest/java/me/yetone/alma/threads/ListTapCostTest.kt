package me.yetone.alma.threads

import android.os.SystemClock
import android.util.Log
import android.view.KeyEvent
import androidx.compose.runtime.Composition
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.ExperimentalComposeRuntimeApi
import androidx.compose.runtime.RecomposeScope
import androidx.compose.runtime.State
import androidx.compose.runtime.currentComposer
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.tooling.CompositionObserver
import androidx.compose.runtime.tooling.observe
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.chat.ChatThread
import me.yetone.alma.chat.Workspace
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.ProvideGlass
import me.yetone.alma.support.JsonValue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.time.Instant

/**
 * PM-384: what a tap on the chat list recomposes, and which state asked for
 * it (`LISTTAP` lines: scopes by their lambda's class, states by their
 * calculation). Opening a chat and going back must not rebuild the list's
 * rows: the LazyColumn's content read the nav path, so every push and pop
 * made a new item provider and re-ran each visible row.
 */
@OptIn(ExperimentalComposeRuntimeApi::class)
@RunWith(AndroidJUnit4::class)
class ListTapCostTest {
    @get:Rule val rule = createComposeRule()
    private var dark by mutableStateOf(false)

    private var scopes = 0
    private val why = HashMap<String, Int>()

    private fun field(o: Any, f: String): Any? {
        var c: Class<*>? = o.javaClass
        while (c != null) { try { return c.getDeclaredField(f).also { it.isAccessible = true }.get(o) } catch (_: NoSuchFieldException) { c = c.superclass } }
        return null
    }

    private fun name(s: Any): String = when (s) {
        is State<*> -> {
            val calc = field(s, "calculation")?.javaClass?.name?.substringAfterLast('.')
            "${s.javaClass.simpleName}${calc?.let { "[$it]" } ?: ""}(${s.value?.let { v -> v.javaClass.simpleName + ":" + v.toString().take(30).replace('\n', ' ') }})"
        }
        else -> s.javaClass.simpleName
    }

    /** Whether a list's rows are the chat list's: the chat opened has none
     *  here, and gets its list's few a frame after its page (postmortem/424). */
    private fun ofTheChatList(provider: Any): Boolean {
        val list = (provider as? State<*>)?.value?.let { field(it, "state") } as? androidx.compose.foundation.lazy.LazyListState
        return list == null || list.layoutInfo.totalItemsCount > 20
    }

    private fun scopeName(r: Any): String = field(r, "block")?.javaClass?.name?.substringAfterLast('.') ?: "?"
    private val who = HashMap<String, Int>()
    private var passes = 0
    private val distinct = java.util.IdentityHashMap<Any, Boolean>()
    private val lazyScopes = java.util.IdentityHashMap<Any, Boolean>()

    private fun measure(label: String, act: () -> Unit): Int {
        rule.waitForIdle()
        scopes = 0; why.clear(); who.clear(); passes = 0; distinct.clear(); lazyScopes.clear()
        var t0 = 0L
        rule.runOnIdle { t0 = SystemClock.currentThreadTimeMillis() }
        act()
        rule.waitForIdle()
        rule.mainClock.advanceTimeBy(1500)
        rule.waitForIdle()
        var t1 = 0L
        rule.runOnIdle { t1 = SystemClock.currentThreadTimeMillis() }
        val top = why.entries.sortedByDescending { it.value }.take(12).joinToString(" | ") { "${it.value}× ${it.key}" }
        Log.i("LISTTAP", "$label: passes=$passes distinct=${distinct.size} lazyDistinct=${lazyScopes.size} scopes=$scopes cpu=${t1 - t0}ms :: $top")
        Log.i("LISTTAP", "  who: " + who.entries.sortedByDescending { it.value }.take(25).joinToString(" | ") { "${it.value}× ${it.key}" })
        return lazyScopes.size
    }

    private fun back() = InstrumentationRegistry.getInstrumentation().sendKeyDownUpSync(KeyEvent.KEYCODE_BACK)

    @Test fun tapsOnTheList() {
        val app = AppModel()
        val now = Instant.now()
        val ws = (0 until 30).mapNotNull { i -> Workspace.from(JsonValue.of("id" to "w$i", "name" to "Project $i", "path" to "/p/$i")) }
        val threads = (0 until 600).mapNotNull { i ->
            ChatThread.from(JsonValue.of(
                "id" to "t$i", "title" to "Chat number $i about something long enough to wrap",
                "createdAt" to now.minusSeconds(i * 600L + 60).toString(), "updatedAt" to now.minusSeconds(i * 600L).toString(),
                "workspaceId" to "w${i % 30}"))
        }
        app.devSeedThreads(threads, ws)
        me.yetone.alma.support.Defaults.set("home.personal", "false")
        rule.setContent {
            val comp = currentComposer.composition
            remember {
                comp.observe(object : CompositionObserver {
                    override fun onBeginComposition(composition: Composition, invalidationMap: Map<RecomposeScope, Set<Any>>) {
                        scopes += invalidationMap.size
                        if (invalidationMap.isNotEmpty()) passes += 1
                        for ((r, set) in invalidationMap) {
                            val n = scopeName(r); who[n] = (who[n] ?: 0) + 1
                            distinct[r] = true
                            if (set.any { name(it).contains("LazyListItemProvider") && ofTheChatList(it) }) lazyScopes[r] = true
                            for (s in set) { val k = name(s); why[k] = (why[k] ?: 0) + 1 }
                        }
                    }
                    override fun onEndComposition(composition: Composition) {}
                })
            }
            CompositionLocalProvider(LocalApp provides app, LocalDark provides dark) {
                ProvideGlass {
                    ThreadsView(app)
                    if (app.settingsOpen) me.yetone.alma.settings.SettingsView(app) { app.settingsOpen = false }
                }
            }
        }
        rule.waitForIdle()
        rule.mainClock.advanceTimeBy(2000)
        for (round in 0 until 3) {
            val open = measure("open[$round]") { rule.onAllNodesWithText("Chat number 3 ", substring = true)[0].performClick() }
            val back = measure("back[$round]") { back() }
            org.junit.Assert.assertEquals("rows rebuilt opening a chat", 0, open)
            org.junit.Assert.assertEquals("rows rebuilt going back", 0, back)
            measure("settings[$round]") { rule.onNodeWithContentDescription("Settings").performClick() }
            measure("settingsBack[$round]") { back() }
        }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("list-tap")!!
        for (scheme in listOf("light", "dark")) {
            rule.runOnIdle { dark = scheme == "dark" }
            rule.mainClock.advanceTimeBy(1000); rule.waitForIdle()
            SystemClock.sleep(600)
            val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
            java.io.File(dir, "list-$scheme.png").outputStream().use { bmp.compress(android.graphics.Bitmap.CompressFormat.PNG, 100, it) }
        }
    }
}
