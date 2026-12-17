package me.yetone.alma.personal

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** Alma's home header: the side buttons level with her face, the
 *  Chat | Today | Routines switch right under her disc and never over it
 *  (it cut her circle off flat), all inside the header's height; light
 *  and dark. */
@RunWith(AndroidJUnit4::class)
class PersonalHeaderShotTest {
    @get:Rule val rule = createComposeRule()

    private val dir: File
        get() = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("personal-shots")!!

    @Test fun header() {
        val app = AppModel()
        var dark by mutableStateOf(false)
        rule.setContent {
            CompositionLocalProvider(LocalApp provides app, LocalDark provides dark) {
                Box(Modifier.fillMaxWidth().background(Theme.Personal.page).testTag("header")) {
                    PersonalHeader(app, PersonalTab.Chat, null, onSearch = {}, onMemory = {}, runs = PersonalRunsModel(), onRuns = {}, setTab = {}, columnButton = false)
                }
            }
        }
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            rule.waitForIdle()
            val header = rule.onNodeWithTag("header").fetchSemanticsNode().boundsInRoot
            val more = rule.onNodeWithContentDescription("More").fetchSemanticsNode().boundsInRoot
            val runs = rule.onNodeWithContentDescription("Running tasks").fetchSemanticsNode().boundsInRoot
            val routines = rule.onNodeWithText("Routines").fetchSemanticsNode().boundsInRoot
            val px = InstrumentationRegistry.getInstrumentation().targetContext.resources.displayMetrics.density
            android.util.Log.i("PersonalHeaderShot", "$scheme header=${header.height / px}dp more=${more.top / px}..${more.bottom / px} routines bottom=${routines.bottom / px}")
            assertEquals(PersonalHeaderHeight.value, header.height / px, 0.5f)
            // Her disc starts 2dp down: its centre is 2 + 36.
            assertEquals(2f + PersonalBadgeSize.value / 2, more.center.y / px, 0.5f)
            assertEquals(2f + PersonalBadgeSize.value / 2, runs.center.y / px, 0.5f)
            // Trailing controls stay clear of her centred 72dp disc (Discord: QC).
            assertTrue(runs.left / px >= header.center.x / px + PersonalBadgeSize.value / 2 + 8f)
            assertTrue(routines.bottom <= header.bottom)
            // The switch starts where her disc ends: her circle is whole.
            assertTrue(routines.top / px >= header.top / px + 2f + PersonalBadgeSize.value - 0.5f)
            val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
            File(dir, "header-$scheme.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
    }
}
