package me.yetone.alma.markdown

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import me.yetone.alma.design.LocalDark
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** A table in a message fills the row when it is narrower and scrolls
 *  sideways when it is wider, without a composition of its own to learn the
 *  row's width (postmortem/422). */
@RunWith(AndroidJUnit4::class)
class MarkdownTableWidthTest {
    @get:Rule val rule = createComposeRule()

    private fun show(markdown: String) = rule.setContent {
        CompositionLocalProvider(LocalDark provides false) { Box(Modifier.width(300.dp)) { MarkdownText(markdown) } }
    }

    @Test fun aNarrowTableFillsTheRow() {
        show("| aa | bb |\n| - | - |\n| 1 | 2 |")
        // Two columns share the 300 dp; a cell's text starts 12 dp in.
        assertEquals(12f, rule.onNodeWithText("aa").getUnclippedBoundsInRoot().left.value, 1f)
        assertEquals(162f, rule.onNodeWithText("bb").getUnclippedBoundsInRoot().left.value, 1.5f)
        assertEquals(288f, rule.onNodeWithText("bb").getUnclippedBoundsInRoot().right.value, 1.5f)
    }

    @Test fun aWideTableScrolls() {
        val long = "word ".repeat(12).trim()
        show("| $long | $long x | end |\n| - | - | - |\n| 1 | 2 | 3 |")
        val end = rule.onNodeWithText("end")
        assertTrue(end.getUnclippedBoundsInRoot().left > 300.dp)
        end.performScrollTo()
        assertTrue(end.getUnclippedBoundsInRoot().right <= 300.dp)
    }
}
