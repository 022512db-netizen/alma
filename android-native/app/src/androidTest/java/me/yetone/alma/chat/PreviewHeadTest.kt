package me.yetone.alma.chat

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import me.yetone.alma.markdown.LocalMarkdownHead
import me.yetone.alma.markdown.LocalMarkdownSelectable
import me.yetone.alma.markdown.MarkdownText
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The preview a long press lifts shows 380 dp of a message, and lays out no
 * more than that: a 12,000-character reply was laid out whole each time its
 * menu opened (postmortem 440). What shows is the same, pixel for pixel.
 */
@RunWith(AndroidJUnit4::class)
class PreviewHeadTest {
    @get:Rule val rule = createComposeRule()

    private fun there(text: String) = rule.onAllNodesWithText(text, substring = true, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private val steps = (1..60).joinToString("\n\n") { "### 第 $it 步\n\n先看 **日志**，再跑 `make verify-$it`。\n\n- 第一项 $it\n- 第二项 $it" }

    @Test fun aLongReplyIsLaidOutOnlyAsFarAsItShows() {
        rule.setContent { MessagePreview(steps, user = false) }
        rule.waitForIdle()
        assertTrue(there("make verify-1"))
        assertEquals("laid out far below what shows", false, there("make verify-40"))
        assertEquals("laid out to its end", false, there("第二项 60"))
    }

    @Test fun aLongPasteIsLaidOutOnlyAsFarAsItShows() {
        val paste = (1..4000).joinToString("\n") { "line $it 粘贴的日志 😀" }
        rule.setContent { MessagePreview(paste, user = true) }
        rule.waitForIdle()
        assertTrue(there("line 1 "))
        assertEquals("laid out to its end", false, there("line 4000 "))
    }

    @Test fun whatShowsIsTheSame() {
        val code = "```swift\n" + (1..200).joinToString("\n") { "let step$it = \"run $it\" // 第 $it 行" } + "\n```"
        val samples = listOf(
            "short" to "好的，已经改好了。",
            "steps" to steps,
            "code first" to code,
            "code later" to "先看这段：\n\n$code\n\n然后重跑。",
            "long list" to (1..150).joinToString("\n") { "$it. 第 $it 项，看 `file$it.kt`" },
            "nested" to "> 引用一段\n>\n> - 里面的列表\n>   - 再里面\n\n1. 一\n   - 二\n\n     三\n2. 四\n\n---\n\n## 标题\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n$steps",
            "alert" to "> [!NOTE]\n> 注意这里\n\n$steps",
            "one paragraph" to "很长的一段话，没有换行。".repeat(400),
        )
        var text by mutableStateOf("")
        var head by mutableStateOf(false)
        rule.setContent {
            CompositionLocalProvider(LocalDark provides false, LocalMarkdownSelectable provides false, LocalMarkdownHead provides if (head) 380.dp else null) {
                Box(Modifier.testTag("box").width(340.dp).height(380.dp).clipToBounds().background(Theme.Surface.background)) {
                    Box(Modifier.wrapContentHeight(Alignment.Top, unbounded = true)) { key(text, head) { MarkdownText(text) } }
                }
            }
        }
        fun shot(t: String, h: Boolean): Bitmap {
            text = t; head = h
            rule.waitForIdle()
            return rule.onNodeWithTag("box").captureToImage().asAndroidBitmap()
        }
        val off = samples.filter { (_, t) -> !shot(t, false).sameAs(shot(t, true)) }.map { it.first }
        assertEquals("looks different when only its top is laid out", emptyList<String>(), off)
    }
}
