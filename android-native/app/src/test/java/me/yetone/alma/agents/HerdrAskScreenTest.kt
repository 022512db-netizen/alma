package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test

/** Claude Code's AskUserQuestion of two questions, as its screen reads
 *  (v2.1.332): the card is on the question the screen is on, and a question
 *  built from the transcript alone is the one at the foot of the screen, not
 *  one whose words show further up (Discord: tuantuantrader). */
class HerdrAskScreenTest {
    private val zhCall = HerdrToolCall.from(JsonValue.parse("""{"id":"t1","name":"AskUserQuestion","done":false,"input":{"questions":[{"question":"用哪个数据库？","header":"方案","multiSelect":false,"options":[{"label":"SQLite 本地文件","description":"用本地 SQLite 文件做同步。"},{"label":"Postgres 服务","description":"用 Postgres 服务做同步。"}]},{"question":"每次同步前都跑一遍测试吗？","header":"测试","multiSelect":false,"options":[{"label":"每次都跑","description":"x"},{"label":"从不","description":"y"}]}]}}""")!!)!!

    private val zhFirst = """

 ▐▛███▛█   Claude Code v2.1.332
▝▜██████▀  Opus 5.5 with high effort · Claude Ultra
 ▝▝   ▝▝   /Volumes/My External Disk 2TB Media/dev/cache/askrepro


❯ Use the AskUserQuestion tool right now with exactly two questions: 1) header "DB", question
  "Which database should the sync use?", options SQLite and Postgres; 2) header "Tests", question
  "Run the tests before each sync?", options "Every time" and "Never". Do nothing else.

⏺ Declined to answer Claude's questions:
  ⎿  · Which database should the sync use? (SQLite / Postgres)
     · Run the tests before each sync? (Every time / Never)

❯ 用 AskUserQuestion 工具一次问我两个问题，用中文：1) header
  "方案"，问题"用哪个数据库？"，选项"SQLite 本地文件"和"Postgres 服务"；2) header
  "测试"，问题"每次同步前都跑一遍测试吗？"，选项"每次都跑"和"从不"。别做别的。









────────────────────────────────────────────────────────────────────────────────────────────────────
←  ☐ 方案  ☐ 测试  ✔ Submit  →

用哪个数据库？

❯ 1. SQLite 本地文件
     用本地 SQLite 文件做同步。
  2. Postgres 服务
     用 Postgres 服务做同步。
  3. Type something.
────────────────────────────────────────────────────────────────────────────────────────────────────
  4. Chat about this

Enter to select · Tab/Arrow keys to navigate · Esc to cancel
"""

    private val enSecond = """


────────────────────────────────────────────────────────────────────────────────────────────────────
←  ☒ DB  ☐ Tests  ✔ Submit  →

Run the tests before each sync?

❯ 1. Every time
     Run the tests before every sync.
  2. Never
     Don't run the tests before syncing.
  3. Type something.
────────────────────────────────────────────────────────────────────────────────────────────────────
  4. Chat about this

Enter to select · Tab/Arrow keys to navigate · Esc to cancel
"""

    private val review = """



────────────────────────────────────────────────────────────────────────────────────────────────────
←  ☒ DB  ☒ Tests  ✔ Submit  →

Review your answers

 ● Which database should the sync use?
   → SQLite
 ● Run the tests before each sync?
   → Every time

❯ 1. Submit answers
  2. Cancel
"""

    @Test fun firstQuestionParses() {
        val a = PendingPrompt.parse(zhFirst)!!.aligned(listOf(zhCall))
        assertEquals("用哪个数据库？", a.question)
        assertEquals("SQLite 本地文件", a.options.first().label)
        assertEquals(0, a.cursor)
        assertEquals(listOf("方案", "测试", "Submit"), a.tabs.map { it.label })
        assertEquals(listOf(false, false, false), a.tabs.map { it.done })
        assertEquals(0, a.tab)
    }

    @Test fun fromCallTakesTheQuestionAtTheFoot() {
        assertEquals("用哪个数据库？", PendingPrompt.fromCall(listOf(zhCall), zhFirst)?.question)
    }

    @Test fun secondParses() {
        val p = PendingPrompt.parse(enSecond)!!
        assertEquals("Run the tests before each sync?", p.question)
        assertEquals(listOf(true, false, false), p.tabs.map { it.done })
        // Read before the transcript's call: the first step not answered.
        assertEquals(1, p.tab)
        assertFalse(p.context?.raw?.contains("←") ?: false)
    }

    @Test fun reviewParses() {
        val p = PendingPrompt.parse(review)!!
        assertEquals("Review your answers", p.question)
        assertEquals(listOf("Submit answers", "Cancel"), p.options.map { it.label })
        assertEquals(2, p.tab)
        assertTrue(p.context?.raw?.contains("→ Every time") == true)
    }
}
