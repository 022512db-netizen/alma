package me.yetone.alma.markdown

import org.junit.Test

class DiagramFenceTest {
    private val samples = listOf(
        "mermaid" to """
flowchart TD
    A[开始] --> B{是否登录?}
    B -->|是| C[进入首页]
    B -->|否| D["登录页 (login)"]
    D --> E((结束))
    %% comment
    style A fill:#f9f,stroke:#333,stroke-width:4px
    classDef green fill:#9f6,stroke:#333;
    click A "https://x.com" "tip"
    subgraph one [子图]
      a1-.->a2
    end
""".trimIndent(),
        "mermaid" to "graph LR\n  A-->B\n  B-- text -->C\n  C==>D\n  D-.->E\n  E --o F\n  F --x G\n  'single\n",
        "mermaid" to "sequenceDiagram\n    Alice->>John: Hello John, how are you?\n    John-->>Alice: Great!\n    Note right of John: it's ok\n",
        "" to "┌──────┐\n│ 开始 │\n└──┬───┘\n   │\n   ▼\n┌──────┐\n│ 结束 │\n└──────┘",
        "text" to "A → B → C\n   ↓\n   D",
        "dot" to "digraph G { a -> b; b -> c [label=\"x\"]; }",
        "plantuml" to "@startuml\nA -> B: hi\n@enduml",
        "svg" to "<svg width=\"10\"><rect x=\"1\"/></svg>",
    )

    @Test fun highlighterHandlesDiagrams() {
        for (dark in listOf(false, true)) for ((lang, code) in samples) {
            Highlighter.attributed(expandTabs(code), lang, dark)
        }
    }

    @Test fun splitAndParseHandleDiagrams() {
        for ((lang, code) in samples) {
            val md = "下面是流程图：\n\n```$lang\n$code\n```\n\n结束。"
            MarkdownSplitter.split(md)
            MarkdownParse.parse(md)
        }
    }
}
