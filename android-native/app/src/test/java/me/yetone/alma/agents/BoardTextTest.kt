package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Test

/** A card's Markdown in a column (X: @JonahFu): its words on one line, rule for rule as iOS and the Mac. */
class BoardTextTest {
    @Test fun plain() {
        val cases = listOf(
            "## Steps\n\n- Open **Settings**\n- [ ] Click [the docs](https://x.dev/d)" to "Steps Open Settings Click the docs",
            "Run:\n```sh\npnpm test\n```\nthen `go vet`" to "Run: pnpm test then go vet",
            "<!-- template: describe the bug -->\n> quoted *note* and ~~old~~ __new__\n\n---\n1. one" to "quoted note and old new one",
            "![shot](https://x.dev/a.png) snake_case_name stays" to "snake_case_name stays",
            "plain text" to "plain text",
        )
        for ((input, want) in cases) assertEquals(input, want, BoardText.plain(input))
    }
}
