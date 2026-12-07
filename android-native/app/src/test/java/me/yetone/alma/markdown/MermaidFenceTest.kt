package me.yetone.alma.markdown

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/** A ```mermaid fence is drawn as its diagram, as on iOS (X: @zzzjjy2011). */
class MermaidFenceTest {
    @Test fun mermaidFencesAreDiagrams() {
        assertTrue(isMermaidFence("```mermaid\nflowchart TD\n  A-->B\n```"))
        assertTrue(isMermaidFence("~~~ Mermaid\ngraph LR\n~~~"))
        assertFalse(isMermaidFence("```js\nconsole.log(1)\n```"))
        assertFalse(isMermaidFence("```\nmermaid\n```"))
    }

    /** The page is iOS's own: both clients draw the same picture. */
    @Test fun thePageIsTheIosOne() {
        val root = generateSequence(File("").absoluteFile) { it.parentFile }.first { File(it, "ios-native/Mermaid").isDirectory }
        for (name in listOf("index.html", "mermaid.min.js")) {
            val ios = File(root, "ios-native/Mermaid/$name").readBytes()
            val android = File(root, "android-native/app/src/main/assets/mermaid/$name").readBytes()
            assertTrue("$name differs", ios.contentEquals(android))
        }
        assertTrue(File(root, "android-native/app/src/main/assets/mermaid/index.html").readText().contains("window.AlmaMermaid"))
    }
}
