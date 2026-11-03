package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test

class PendingPromptAlignTest {
    private val permission = """
╭──────────────────────────────────────────────────────────╮
│ Bash command                                             │
│                                                          │
│   rm -rf build                                           │
│   Remove the build folder                                │
│                                                          │
│ Do you want to proceed?                                  │
│ ❯ 1. Yes                                                 │
│   2. Yes, and don't ask again for rm commands in ~/x     │
│   3. No, and tell Claude what to do differently (esc)    │
╰──────────────────────────────────────────────────────────╯
"""
    private fun call(json: String) = HerdrToolCall.from(JsonValue.parse(json)!!)!!

    @Test fun questionTakesTheTranscriptsWords() {
        val screen = """
 ←  ☐ Home screen  ☐ Dark mode  ✔ Submit  →

In the mockup the iOS home screen is one continuous    Run `git add :/android
conversation with Alma. How should the real app work?  counts.

❯ 1. Personal thread on top (Recommended)   ┌────────────────
  2. Restyle only                           │ In the mockup
  3. Fully replace                     s/AgentComposerField.kt
  4. Type something.                   Run `git
  5. Chat about this
"""
        val ask = call("""
        {"id":"t1","name":"AskUserQuestion","done":false,"input":{"questions":[
          {"question":"Today the app opens on a list of threads. How should the real app work?","header":"Home screen",
           "options":[{"label":"Personal thread on top (Recommended)","description":"Pin it above the list"},
                      {"label":"Restyle only","description":"Keep the list"},
                      {"label":"Fully replace","description":"One conversation"}]},
          {"question":"Dark mode?","header":"Dark mode","options":[{"label":"Follow the system"},{"label":"Always dark"}]}]}}
        """)
        val p = PendingPrompt.parse(screen)!!.aligned(listOf(ask))
        assertEquals("Today the app opens on a list of threads. How should the real app work?", p.question)
        assertEquals("Home screen", p.header)
        assertEquals(listOf("Personal thread on top (Recommended)", "Restyle only", "Fully replace", "Type something.", "Chat about this"), p.options.map { it.label })
        assertEquals(listOf("Pin it above the list", "Keep the list", "One conversation", null, null), p.options.map { it.detail })
        assertNull(p.context)
        assertEquals(0, p.cursor)
        assertTrue(p.isFreeText(3))
        val moved = screen.replace("❯ 1.", "  1.").replace("  2. Restyle only   ", "❯ 2. Restyle only   ")
            .replace("s/AgentComposerField.kt", "  something else here")
        val q = PendingPrompt.parse(moved)!!.aligned(listOf(ask))
        assertEquals(1, q.cursor)
        assertTrue(q.isSameQuestion(p))
    }

    @Test fun theNextQuestionMatchesItsChoices() {
        val screen = "Dark mode?\n❯ 1. Follow the system      x\n  2. Always dark     y\n  3. Type something."
        val ask = call("""{"id":"t1","name":"AskUserQuestion","input":{"questions":[
          {"question":"Home?","header":"Home","options":[{"label":"A"},{"label":"B"}]},
          {"question":"Dark mode?","header":"Dark mode","options":[{"label":"Follow the system"},{"label":"Always dark"}]}]}}""")
        val p = PendingPrompt.parse(screen)!!.aligned(listOf(ask))
        assertEquals("Dark mode", p.header)
        assertEquals(listOf("Follow the system", "Always dark", "Type something."), p.options.map { it.label })
    }

    @Test fun unrelatedCallLeavesTheScreen() {
        val ask = call("""{"id":"t1","name":"AskUserQuestion","input":{"questions":[{"question":"Q","options":[{"label":"Red"},{"label":"Green"}]}]}}""")
        val raw = PendingPrompt.parse(permission)!!
        assertEquals(raw, raw.aligned(listOf(ask)))
    }

    @Test fun permissionTakesTheWholeCommand() {
        val screen = """
──────────────────────────────────────────
 Bash command
 Clone it
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌
 │ cd ~/magpie-wt/ && git clone -q https://gi   │ 170 -  var
 │ plugins-rr && git log      │ 171 +
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌

 Do you want to proceed?
 ❯ 1. Yes
   2. No
"""
        val bash = call("""{"id":"t2","name":"Bash","input":{"command":"cd ~/magpie-wt/ && git clone -q https://github.com/a/plugins plugins-rr && git log --oneline -1","description":"Clone plugins repo"}}""")
        val other = call("""{"id":"t3","name":"Bash","input":{"command":"ls -la"}}""")
        val p = PendingPrompt.parse(screen)!!.aligned(listOf(bash, other))
        assertEquals("cd ~/magpie-wt/ && git clone -q https://github.com/a/plugins plugins-rr && git log --oneline -1", p.context?.command)
        assertEquals(listOf("Clone plugins repo"), p.context?.detail)
        assertEquals("Bash command", p.context?.title)
    }
}
