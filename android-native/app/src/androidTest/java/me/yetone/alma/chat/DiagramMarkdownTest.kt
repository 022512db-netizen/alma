package me.yetone.alma.chat

import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.Text
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import kotlinx.coroutines.launch
import me.yetone.alma.markdown.MarkdownText
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class DiagramMarkdownTest {
    @get:Rule val rule = createComposeRule()

    private val mermaid = """
下面是流程图：

```mermaid
flowchart TD
    A[开始] --> B{是否登录?}
    B -->|是| C[进入首页]
    B -->|否| D["登录页 (login)"]
    D --> E((结束))
    style A fill:#f9f,stroke:#333,stroke-width:4px
```

```
┌──────┐
│ 开始 │
└──┬───┘
   ▼
```

结束。
""".trimIndent()

    @Test fun mermaidFenceScrollsIntoView() {
        lateinit var scrollTo: (Int) -> Unit
        rule.setContent {
            val state = rememberLazyListState()
            val scope = rememberCoroutineScope()
            scrollTo = { i -> scope.launch { state.scrollToItem(i) } }
            LazyColumn(Modifier.fillMaxSize(), state = state) {
                items(40) { i ->
                    if (i % 5 == 3) MarkdownText(mermaid) else Text("消息 $i\n".repeat(8))
                }
            }
        }
        for (i in 0 until 40) { rule.runOnIdle { scrollTo(i) }; rule.waitForIdle() }
        for (i in 39 downTo 0) { rule.runOnIdle { scrollTo(i) }; rule.waitForIdle() }
    }
}
