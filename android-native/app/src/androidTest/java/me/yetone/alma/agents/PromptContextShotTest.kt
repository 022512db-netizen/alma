package me.yetone.alma.agents

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.design.*
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** The permission card for the real pane screens of
 *  desktop-native/internal/herdr/testdata/permission-screens (pushed to
 *  /data/local/tmp/prompt-fixtures), to look at by eye: the command whose start is off
 *  the top of the screen, folded and opened up, and the whole panel. The
 *  card is the banner's: its context view and keys line are the app's own. */
@RunWith(AndroidJUnit4::class)
class PromptContextShotTest {
    @get:Rule val rule = createComposeRule()

    private val files = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir(null)!!

    /** Read as the shell, which pushed them to /data/local/tmp: the app
     *  can't open files adb put in its own folder. */
    private fun prompt(name: String): PendingPrompt {
        val fd = InstrumentationRegistry.getInstrumentation().uiAutomation.executeShellCommand("cat /data/local/tmp/prompt-fixtures/$name")
        val text = android.os.ParcelFileDescriptor.AutoCloseInputStream(fd).use { it.readBytes().toString(Charsets.UTF_8) }
        return PendingPrompt.parse(ANSIText.strip(text))!!
    }

    @Test fun permissionCards() {
        var dark by mutableStateOf(false)
        var shown by mutableStateOf(prompt("screenshot-2026-11-30-112x33.txt"))
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark) {
                Column(Modifier.fillMaxSize().background(Theme.Surface.background).padding(top = 48.dp, bottom = 24.dp)) {
                    Spacer(Modifier.weight(1f))
                    val p = shown
                    Column(
                        Modifier.padding(horizontal = Theme.Spacing.gutter).fillMaxWidth()
                            .floatingChrome(RoundedCornerShape(24.dp))
                            .padding(14.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            AgentStatusDot(AgentStatus.Blocked)
                            T(p.question ?: "Waiting for you", IosFont.subheadline.semibold, Theme.Text.primary, Modifier.weight(1f), maxLines = 3)
                            Box(
                                Modifier.size(30.dp).clip(CircleShape).background(Theme.Text.primary.copy(alpha = 0.08f)),
                                contentAlignment = Alignment.Center,
                            ) { Sym("rectangle.and.text.magnifyingglass", IosFont.footnote.semibold, Theme.Text.secondary) }
                        }
                        p.context?.let { PromptContextView(it) {} }
                        p.options.forEach { option ->
                            Row(
                                Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp))
                                    .background(if (option.selected) Theme.accent.copy(alpha = 0.16f) else Theme.Text.primary.copy(alpha = 0.06f))
                                    .padding(horizontal = 12.dp, vertical = 10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                T(option.number, IosFont.subheadline.copy(fontFeatureSettings = "tnum"), Theme.Text.secondary)
                                T(option.label, IosFont.subheadline, Theme.Text.primary, Modifier.weight(1f))
                            }
                        }
                        p.hints?.let { PromptHints(it) }
                    }
                }
            }
        }
        val dir = File(files, "prompt-shots").apply { mkdirs() }
        fun save(name: String) {
            rule.waitForIdle()
            Thread.sleep(800)
            val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
            File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            shown = prompt("screenshot-2026-11-30-112x33.txt")
            rule.waitForIdle()
            save("report-112x33-collapsed-$scheme")
            rule.onNodeWithText("Show all", substring = true).performClick()
            save("report-112x33-expanded-$scheme")
            shown = prompt("heredoc-full-120x75.txt")
            rule.waitForIdle()
            save("full-panel-120x75-collapsed-$scheme")
            rule.onNodeWithText("Show all", substring = true).performClick()
            save("full-panel-120x75-expanded-$scheme")
        }
    }
}
