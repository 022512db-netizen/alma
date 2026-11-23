package me.yetone.alma.agents

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import me.yetone.alma.markdown.LocalTextMarker
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** An agent's chat with the find bar's matches marked, and with a sent
 *  quote's cite card, to look at by eye. */
@RunWith(AndroidJUnit4::class)
class HerdrPaneShotTest {
    @get:Rule val rule = createComposeRule()

    private fun item(id: String, kind: HerdrChatItem.Kind, text: String) =
        HerdrChatItem(id, kind, text, emptyList(), null, false)

    private val U = HerdrChatItem.Kind.User
    private val A = HerdrChatItem.Kind.Assistant

    private val items = listOf(
        item("c1", U, "The archive fails on CI since the deployment target went to 17. Find out why and fix it."),
        item("c4", A, "The vendored SQLite framework only has an iOS 15 slice, so the linker skips it once the target is 17. I rebuilt it for every slice and the archive passes again."),
        item("c5", A, "Three files changed: `project.yml`, the build script, and the framework itself. The other targets were already on 17."),
        item("c6", U, "> only has an iOS 15 slice, so the linker skips it\n\nWhy didn't the iOS 15 build catch this?"),
        item("c7", A, "It linked against the 15 slice it had, so nothing was missing there. Only a target past 15 needs a slice the framework didn't have."),
        item("c8", U, "> ld: framework 'SQLite' not found for architecture arm64\n\nSame error on the Mac target?"),
        item("c9", A, "No: the Mac target links the system SQLite, not the vendored one."),
    )

    @Test fun findAndQuote() {
        var dark by mutableStateOf(false)
        var finding by mutableStateOf(true)
        val cites = HerdrQuote.cites(items, "p3")
        val groups = AgentChatGroup.grouping(items)
        val find = AgentFindState().apply {
            query = "slice"
            hits = AgentFind.hits("slice", items, cites, cache)
            index = 1
            open = true
        }
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark, LocalHerdrCites provides cites) {
                Column(Modifier.fillMaxSize().background(Theme.Surface.background).padding(top = 48.dp, bottom = 24.dp)) {
                    Column(
                        Modifier.weight(1f).padding(horizontal = 16.dp),
                        verticalArrangement = Arrangement.spacedBy(14.dp, Alignment.Bottom),
                    ) {
                        groups.forEach { g ->
                            val mark = if (finding) find.mark(g.id) else null
                            CompositionLocalProvider(LocalTextMarker provides mark?.let { AgentFind.marker(it, dark) }) {
                                AgentChatGroupView(g)
                            }
                        }
                    }
                    if (finding) {
                        Spacer(Modifier.height(10.dp))
                        AgentFindBar(find, hasOlder = false)
                    }
                }
            }
        }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("pane-shots")!!
        fun save(name: String) {
            rule.waitForIdle()
            Thread.sleep(700)
            val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
            File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            finding = true
            save("find-$scheme")
            finding = false
            save("quote-$scheme")
        }
    }
}
