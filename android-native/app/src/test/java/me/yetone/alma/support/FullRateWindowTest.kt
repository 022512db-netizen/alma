package me.yetone.alma.support

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** A window that takes the focus and asks for no rate holds the whole app
 *  at the system's default, 60 Hz on many phones (postmortem 425). */
class FullRateWindowTest {
    private val opens = Regex("""(?<![\w.]|fun )(?:androidx\.compose\.ui\.window\.)?(Dialog|ModalBottomSheet|Popup|AlertDialog|BasicAlertDialog|DropdownMenu)\(""")
    private val asks = Regex("""\b(FullRateWindow|DialogBarGlyphs|DialogDim)\(|focusable = false""")

    @Test fun everyWindowAsksForThePagesRate() {
        val root = File("src/main/java").takeIf { it.isDirectory } ?: File("app/src/main/java")
        assertTrue("sources at ${root.absolutePath}", root.isDirectory)
        val silent = ArrayList<String>()
        var found = 0
        root.walkTopDown().filter { it.extension == "kt" }.forEach { f ->
            val lines = f.readLines()
            lines.forEachIndexed { i, l ->
                val code = l.trim()
                if (code.startsWith("*") || code.startsWith("//") || code.startsWith("/*") || !opens.containsMatchIn(l)) return@forEachIndexed
                found++
                if (lines.subList(i, minOf(i + 40, lines.size)).none { asks.containsMatchIn(it) }) silent += "${f.name}:${i + 1}"
            }
        }
        assertTrue("found $found windows", found >= 8)
        assertEquals("windows that ask for no refresh rate", emptyList<String>(), silent)
    }
}
