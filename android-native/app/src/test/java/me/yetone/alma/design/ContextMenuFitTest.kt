package me.yetone.alma.design

import org.junit.Assert.assertEquals
import org.junit.Test

/** A message's long-press menu fits between the bars and scrolls past that (Discord: flyingcrp). */
class ContextMenuFitTest {
    @Test fun theMenuLeavesThePreviewItsMinimum() {
        // 2000px of room, 16 gap, 96 for the preview: the menu may take 1888.
        assertEquals(1888, contextMenuHeightCap(room = 2000, gap = 16, minPreview = 96))
    }

    @Test fun aTallSourceStillLeavesTheMenuHalfTheRoom() {
        assertEquals(1000, contextMenuHeightCap(room = 2000, gap = 16, minPreview = 1900))
    }

    @Test fun noRoomIsNoMenuHeight() {
        assertEquals(0, contextMenuHeightCap(room = 0, gap = 16, minPreview = 96))
    }
}
