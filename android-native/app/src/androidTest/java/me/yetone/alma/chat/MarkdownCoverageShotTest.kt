package me.yetone.alma.chat

import android.graphics.Bitmap
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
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
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import me.yetone.alma.markdown.MarkdownText
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** The markdown an assistant writes when asked to show every syntax it knows
 *  (X: pancraslu89217), drawn to PNGs to look at by eye. */
@RunWith(AndroidJUnit4::class)
class MarkdownCoverageShotTest {
    @get:Rule val rule = createComposeRule()

    private val sample = """
粗体、**粗体**、*斜体*、***粗斜体***、~~删除线~~、`行内代码`。

[行内链接](https://example.com)、[引用式链接][gfm]、隐式 [gfm][]。

[gfm]: https://github.github.com/gfm/

> 这是引用。
> 引用里可以有**粗体**和`代码`。

- [x] 已完成的任务
- [ ] 没完成的任务

    列表项的第二段

脚注在这句话后面。[^note] 还有一个[^1]。

[^1]: 脚注内容，能放 `代码` 和 **格式**。
[^note]: 具名脚注。

<kbd>Cmd</kbd> + <kbd>K</kbd>

H<sub>2</sub>O 和 E = mc<sup>2</sup>

<mark>高亮</mark> 和 <ins>下划线插入</ins>、<u>下划线</u>

<abbr title="CommonMark">CM</abbr> 是一种规范。

第三行。<br>第四行靠 <br> 换行。

<details>
<summary>点开才看见的折叠内容</summary>

折叠里面也可以写 **Markdown**。

</details>

行内公式 ${'$'}E = mc^2${'$'}，块级公式：

${'$'}${'$'} \int_0^1 x^2 \, dx = \frac{1}{3} ${'$'}${'$'}

> [!NOTE]
> 这是 GitHub 风格的注意框。

> [!TIP]
> 提示框。

> [!IMPORTANT]
> 重要。

> [!WARNING]
> 警告。

> [!CAUTION]
> 小心。
""".trimIndent()

    @Test fun rendersTheSample() {
        var dark by mutableStateOf(false)
        lateinit var scroll: ScrollState
        rule.setContent {
            scroll = rememberScrollState()
            CompositionLocalProvider(LocalDark provides dark) {
                Box(Modifier.fillMaxSize().background(Theme.Surface.background).verticalScroll(scroll).padding(16.dp)) {
                    MarkdownText(sample)
                }
            }
        }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("md-shots")!!
        rule.onNodeWithText("点开才看见的折叠内容").performClick()
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            rule.waitForIdle()
            var page = 0
            rule.runOnIdle { runBlocking { scroll.scrollTo(0) } }
            while (true) {
                rule.waitForIdle()
                Thread.sleep(300)
                val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
                File(dir, "md-$scheme-$page.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
                if (scroll.value >= scroll.maxValue || page > 6) break
                val step = bmp.height - 200
                rule.runOnIdle { runBlocking { scroll.scrollTo(minOf(scroll.maxValue, scroll.value + step)) } }
                page++
            }
        }
    }
}
