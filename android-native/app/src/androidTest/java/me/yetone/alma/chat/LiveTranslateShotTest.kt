package me.yetone.alma.chat

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.agents.AgentChatGroup
import me.yetone.alma.agents.AgentChatGroupView
import me.yetone.alma.agents.HerdrChatItem
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import me.yetone.alma.networking.DirectBackend
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.net.URI

/** An agent's English reply translated live, against a real Alma (the
 *  `translateUrl` instrumentation argument, e.g. http://10.0.2.2:23002),
 *  as PNGs in the app's files/lt-shots. Skipped without it. */
@RunWith(AndroidJUnit4::class)
class LiveTranslateShotTest {
    @get:Rule val rule = createComposeRule()

    private val reply = "The menu test taps Settings before the menu has finished opening, so on a slow runner the tap lands on nothing.\n\n" +
        "- **What fails:** `MenuUITests.testOpensSettings`, 3 runs in 20, only on CI.\n" +
        "- **Why:** the menu animates in for 0.25 s and the test taps the button as soon as the menu exists, not when it can be hit.\n" +
        "- **Fix:** wait for the button itself with `waitForExistence(timeout: 2)` before tapping it.\n\n" +
        "```swift\nXCTAssertTrue(app.buttons[\"Settings\"].waitForExistence(timeout: 2))\napp.buttons[\"Settings\"].tap()\n```\n\n" +
        "Next I'll run the whole UI suite once to make sure nothing else taps a menu too early.\n"

    @Test fun threeModes() {
        val url = InstrumentationRegistry.getArguments().getString("translateUrl")
        assumeTrue("no translateUrl", url != null)
        val items = listOf(
            HerdrChatItem("u1", HerdrChatItem.Kind.User, "Find why it flakes and fix it.", emptyList(), null, false),
            HerdrChatItem("a1", HerdrChatItem.Kind.Assistant, reply, emptyList(), null, false),
        )
        val groups = AgentChatGroup.grouping(items)
        LiveTranslator.attach(DirectBackend(URI(url!!)))
        var dark by mutableStateOf(false)
        rule.runOnUiThread { LiveTranslator.choose(LiveMode.Bilingual) }
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark) {
                Column(
                    Modifier.fillMaxSize().background(Theme.Surface.background).verticalScroll(rememberScrollState())
                        .padding(top = 48.dp, bottom = 24.dp, start = 16.dp, end = 16.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) { groups.forEach { AgentChatGroupView(it) } }
            }
        }
        rule.waitUntil(60_000) { LiveTranslator.got.size >= 5 }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("lt-shots")!!
        fun save(name: String) {
            rule.waitForIdle()
            Thread.sleep(700)
            val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
            File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            for (m in listOf(LiveMode.Bilingual, LiveMode.Translation, LiveMode.Original)) {
                rule.runOnUiThread { LiveTranslator.choose(m) }
                save("android-lt-${m.name.lowercase()}-$scheme")
            }
            rule.runOnUiThread { LiveTranslator.choose(LiveMode.Bilingual) }
            rule.waitUntil(30_000) { LiveTranslator.got.size >= 5 }
        }
    }
}
