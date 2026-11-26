package me.yetone.alma.personal

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import me.yetone.alma.support.L10n
import org.junit.After
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/**
 * The Today tab as the phone shows it: the header under the status bar
 * with Alma drawn in her WebView, taken from the screen itself (a compose
 * capture leaves her out).
 */
@RunWith(AndroidJUnit4::class)
class TodayScreenShotTest {
    @get:Rule val rule = createComposeRule()

    private val before = L10n.choice

    @After fun restore() = L10n.set(before)

    @Test fun screen() {
        L10n.set(L10n.ZH)
        val app = AppModel()
        val model = TodayModel().also { it.seed(TodaySpan.Today, TodaySamples.page("inbox")) }
        rule.setContent {
            CompositionLocalProvider(LocalApp provides app, LocalDark provides false) {
                val statusTop = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()
                Box(Modifier.fillMaxSize().background(Theme.Personal.page)) {
                    TodayContent(model, top = statusTop + PersonalHeaderHeight) {}
                    Box(Modifier.fillMaxWidth().statusBarsPadding()) {
                        PersonalHeader(app, PersonalTab.Today, null, onSearch = {}, onMemory = {}, runs = PersonalRunsModel(), onRuns = {}, setTab = {}, columnButton = false)
                    }
                }
            }
        }
        rule.waitForIdle()
        // Her page loads and draws in the WebView on real time.
        Thread.sleep(6000)
        rule.waitForIdle()
        val ins = InstrumentationRegistry.getInstrumentation()
        val bmp = ins.uiAutomation.takeScreenshot()
        val dir = ins.targetContext.getExternalFilesDir("today-shots")!!
        File(dir, "today-screen-inbox-light.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }
}
