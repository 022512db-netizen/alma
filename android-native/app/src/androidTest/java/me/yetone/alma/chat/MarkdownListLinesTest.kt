package me.yetone.alma.chat

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import me.yetone.alma.markdown.MarkdownText
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/**
 * An ordered list whose items mix Chinese, inline code and paths long enough
 * to wrap: each item's last line was drawn under the next item's first
 * (X: @Oxidane1). At every text size, each item's first line must sit a
 * whole line below the last line of the item before it.
 */
@RunWith(AndroidJUnit4::class)
class MarkdownListLinesTest {
    @get:Rule val rule = createComposeRule()

    private val sample = """
1. **证据等待太重**：`evidence_wait_*`、`site-check` 三次自检）在服务极其特化的异步文件等待，一般 Epic 只需要 `done` / `decision` / `blocked` 三态就够。
2. **默认关闭或精简多轮 `spec-audit` 自动拆单**：audit.py 目前默认最多跑 6 轮审计并自动生成 `spec-gap-*` 跟进任务。日常跑 Epic 更可控的做法是：只在显式传了 `completion_spec` 时跑 1 轮最终验收，发现 gap 直接报给协调器/人决定，而不是自动循环。
3. **顺便注意 `herdr-batch` 本身的一个小坑**：刚才派发 Codex 时发现 `~/.local/share/magpie/skills/herdr-orchestration/herdr-batch` 的参数在 `--cwd` 之后会被吞掉。
4. 最后一项，只有一行。
""".trimIndent()

    // A unique piece of each item's text.
    private val items = listOf("证据等待太重", "默认关闭或精简多轮", "顺便注意", "最后一项")

    private fun SemanticsNodeInteraction.layout(): TextLayoutResult {
        val node: SemanticsNode = fetchSemanticsNode()
        val out = ArrayList<TextLayoutResult>()
        node.config[SemanticsActions.GetTextLayoutResult].action?.invoke(out)
        return out.first()
    }

    @Test fun itemsNeverDrawIntoEachOther() {
        val base = InstrumentationRegistry.getInstrumentation().targetContext.resources.displayMetrics.density
        var fontScale by mutableStateOf(1f)
        var widthDp by mutableStateOf(360)
        rule.setContent {
            CompositionLocalProvider(LocalDark provides true, LocalDensity provides Density(base, fontScale)) {
                // Laid out whole even where it runs past the screen.
                Box(Modifier.wrapContentHeight(Alignment.Top, unbounded = true).background(Theme.Surface.background).padding(16.dp).width(widthDp.dp)) { MarkdownText(sample) }
            }
        }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("md-list-lines")!!
        val failures = ArrayList<String>()
        for (fs in listOf(0.85f, 1f, 1.15f, 1.3f, 1.5f, 1.8f, 2f)) for (w in listOf(320, 360, 392)) {
            fontScale = fs
            widthDp = w
            rule.waitForIdle()
            // Each item's first and last baseline where it's drawn: its own
            // box, wherever it was placed (not clipped to its parent's).
            val firsts = ArrayList<Float>()
            val lasts = ArrayList<Float>()
            var pitch = 0f
            for (t in items) {
                val n = rule.onNodeWithText(t, substring = true)
                val top = n.fetchSemanticsNode().positionInRoot.y
                val l = n.layout()
                firsts += top + l.getLineBaseline(0)
                lasts += top + l.getLineBaseline(l.lineCount - 1)
                if (l.lineCount > 1) pitch = maxOf(pitch, (l.getLineBaseline(l.lineCount - 1) - l.getLineBaseline(0)) / (l.lineCount - 1))
                println("MDLINES fs=$fs w=$w '$t' lines=${l.lineCount} h=${l.size.height} top=$top")
            }
            // The next item starts a whole line below the last one ends; the
            // trimmed line spacing (1.5dp off each end) is all it may lose.
            val least = pitch - 2 * 1.5f * base - 1f
            for (i in 0 until items.size - 1) {
                val gap = firsts[i + 1] - lasts[i]
                if (gap < least) failures += "fs=$fs w=$w: item ${i + 2}'s first line is ${gap}px below item ${i + 1}'s last (a line is ${pitch}px)"
            }
            if (fs == 1f && w == 360 || fs == 1.3f && w == 360) {
                val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
                File(dir, "list-fs$fs-w$w.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
            }
        }
        failures.forEach { println("MDLINES FAIL $it") }
        // Kept where adb can pull them once the app is gone.
        val label = InstrumentationRegistry.getArguments().getString("label") ?: "run"
        val fd = InstrumentationRegistry.getInstrumentation().uiAutomation.executeShellCommand("cp -r ${dir.path} /data/local/tmp/md-list-lines-$label")
        android.os.ParcelFileDescriptor.AutoCloseInputStream(fd).use { it.readBytes() }
        assertTrue(failures.joinToString("\n"), failures.isEmpty())
    }
}
