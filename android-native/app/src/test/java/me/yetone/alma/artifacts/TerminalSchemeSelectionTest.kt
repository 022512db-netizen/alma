package me.yetone.alma.artifacts

import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class TerminalSchemeSelectionTest {
    @Test
    fun selectionHighlightHasHighContrastOnEveryScheme() {
        val all = listOf(TerminalScheme.almaLight, TerminalScheme.almaDark) + TerminalScheme.base46
        for (scheme in all) {
            val (selBg, selFg) = scheme.selectionColors()
            assertNotEquals("selection bg equals terminal bg on ${scheme.id}", scheme.background, selBg)
            val bgContrast = TerminalScheme.contrastRatio(selBg, scheme.background)
            val fgContrast = TerminalScheme.contrastRatio(selFg, selBg)
            assertTrue("${scheme.id}: bg contrast $bgContrast < 3.0", bgContrast >= 3.0)
            assertTrue("${scheme.id}: fg contrast $fgContrast < 4.5", fgContrast >= 4.5)
        }
    }
}
