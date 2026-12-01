package me.yetone.alma.design

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** A send's wave through a chat, frame by frame (the shader compiles, the
 *  rows bend and settle), to look at by eye. */
@RunWith(AndroidJUnit4::class)
class SendRippleShotTest {
    @get:Rule val rule = createComposeRule()

    @Test fun wave() {
        val ripple = SendRipple()
        val lines = List(14) { i ->
            if (i % 3 == 2) "Rebuilt the vendored framework for every slice; the archive passes again and the upload is waiting for review."
            else "Line $i — the linker skips the iOS 15 slice once the deployment target is 17."
        }
        rule.mainClock.autoAdvance = false
        rule.setContent {
            CompositionLocalProvider(LocalDark provides false) {
                Box(Modifier.fillMaxSize().background(Theme.Surface.background)) {
                    LazyColumn(
                        Modifier.fillMaxSize().sendRipple(ripple),
                        contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 48.dp, bottom = 120.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        items(lines.size) { Text(lines[it], fontSize = 16.sp, color = Theme.Text.primary) }
                    }
                    Box(
                        Modifier.align(Alignment.BottomCenter).padding(16.dp).fillMaxWidth().height(52.dp)
                            .sendRippleSource(ripple).clip(RoundedCornerShape(26.dp)).background(Theme.Surface.cell),
                    )
                }
            }
        }
        rule.mainClock.advanceTimeBy(500)
        rule.runOnIdle { ripple.fire() }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("ripple-shots")!!
        var at = 0L
        for (ms in listOf(0L, 32L, 64L, 96L, 128L, 192L, 256L, 352L, 480L, 900L)) {
            rule.mainClock.advanceTimeBy(ms - at)
            at = ms
            rule.waitForIdle()
            val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
            File(dir, "ripple-%04d.png".format(ms)).outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
    }
}
