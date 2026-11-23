package me.yetone.alma.agents

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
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
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** The agents list's folding sections (iOS DevFoldSurface): unfolded,
 *  mid-fold, folded and mid-unfold, light and dark. */
@RunWith(AndroidJUnit4::class)
class SectionFoldShotTest {
    @get:Rule val rule = createComposeRule()

    private val titles = listOf("Pinned", "Needs You", "Working", "Settled")
    private val counts = listOf(2, 4, 2, 3)

    private val dir: File
        get() = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("fold-shots")!!

    private fun shot(name: String, advance: Long) {
        rule.mainClock.advanceTimeBy(advance)
        val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
        File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    @Test fun foldAndUnfold() {
        rule.mainClock.autoAdvance = false
        var dark by mutableStateOf(false)
        val folded = mutableStateListOf(false, false, false, false)
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark) {
                val folds = rememberSectionFolds()
                LazyColumn(Modifier.fillMaxSize().background(Theme.Surface.background).statusBarsPadding()) {
                    for (i in titles.indices) {
                        item(titles[i]) {
                            Column(foldingSection()) {
                                FoldHeader(titles[i], counts[i], folds.looksFolded(titles[i], folded[i])) {
                                    folds.toggle(titles[i], folded[i]) { folded[i] = it }
                                }
                                if (!folded[i]) Column(Modifier.foldingRows(folds, titles[i])) {
                                    repeat(counts[i]) { r -> Row(titles[i], r) }
                                }
                                Spacer(Modifier.height(18.dp))
                            }
                        }
                    }
                }
            }
        }
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            shot("fold-1-open-$scheme", 400)
            rule.onNodeWithText("Needs You").performClick()
            // The rows go the frame after the tap; the sections below slide up.
            shot("fold-2-folding-$scheme", 120)
            shot("fold-3-folded-$scheme", 500)
            assertEquals(true, folded[1])
            rule.onNodeWithText("Needs You").performClick()
            // The space opens, the rows fade in as it does.
            shot("fold-4-unfolding-$scheme", 140)
            shot("fold-5-open-$scheme", 500)
            assertEquals(false, folded[1])
        }
    }

    @androidx.compose.runtime.Composable
    private fun Row(title: String, r: Int) {
        androidx.compose.foundation.layout.Row(
            Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = androidx.compose.ui.Alignment.CenterVertically,
        ) {
            Box(Modifier.size(8.dp).background(Sys.green, CircleShape))
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                T("$title chat ${r + 1}", IosFont.body, Theme.Text.primary)
                T("some preview text of the last message", IosFont.footnote, Theme.Text.secondary, maxLines = 1)
            }
        }
    }
}
