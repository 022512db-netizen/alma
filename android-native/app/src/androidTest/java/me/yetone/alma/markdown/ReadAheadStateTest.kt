package me.yetone.alma.markdown

import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.MultiParagraphIntrinsics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.createFontFamilyResolver
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.sp
import androidx.emoji2.text.EmojiCompat
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlin.concurrent.thread
import org.junit.After
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/**
 * PM-462: the first text measured in the process makes a state of Compose's
 * own (whether the emoji font has loaded). Replies are read ahead off the
 * main thread, so it may be made there while the chat is being composed, and
 * the composer reading it threw: Alma closed as it opened a chat.
 */
@RunWith(AndroidJUnit4::class)
class ReadAheadStateTest {
    private val density = Density(3f)
    private val fonts = createFontFamilyResolver(InstrumentationRegistry.getInstrumentation().targetContext)
    private val before = MarkdownAhead.look

    private val emoji = if (EmojiCompat.isConfigured()) EmojiCompat.get() else null

    /** The emoji font on its way, and no text measured yet, as when Alma has just opened. */
    @Before fun justOpened() {
        // Forgotten while there is no emoji font at all: the state is then made
        // by the first text, not here.
        EmojiCompat.reset(null as EmojiCompat?)
        forgetFontState()
        EmojiCompat.reset(object : EmojiCompat.Config({ /* never answers */ }) {})
        MarkdownAhead.look = MarkdownAhead.Look(false, density, fonts)
    }

    @After fun putBack() {
        MarkdownAhead.look = before
        EmojiCompat.reset(emoji)
        forgetFontState()
    }

    private fun forgetFontState() {
        val status = Class.forName("androidx.compose.ui.text.platform.EmojiCompatStatus")
        status.methods.first { it.name.startsWith("setDelegateForTesting") }.invoke(status.getField("INSTANCE").get(null), null)
    }

    private fun measure() = MultiParagraphIntrinsics(AnnotatedString("Message Alma"), TextStyle(fontSize = 17.sp), emptyList(), density, fonts).maxIntrinsicWidth

    /** The composer's text, in a frame that began before [ahead] ran elsewhere. */
    private fun composerDuring(ahead: () -> Unit): Float {
        val frame = Snapshot.takeSnapshot()
        try {
            thread(block = ahead).join()
            return frame.enter { measure() }
        } finally {
            frame.dispose()
        }
    }

    @Test fun measuringOffTheMainThreadAloneBreaksTheFrame() {
        assertThrows(IllegalStateException::class.java) { composerDuring { measure() } }
    }

    @Test fun aReplyReadAheadDoesNot() {
        assertTrue(composerDuring { MarkdownAhead.reply("A reply with **bold** words, read ahead ${System.nanoTime()}.") } > 0)
    }
}
