package me.yetone.alma.design

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SplitSidebarTest {
    @Test fun onShowTheListStandsWhateverIsOpen() {
        assertFalse(splitListHidden(putAway = false, pageOpen = true))
        assertFalse(splitListHidden(putAway = false, pageOpen = false))
    }

    @Test fun putAwayItLeavesWhenAPageTakesItsPlace() {
        assertTrue(splitListHidden(putAway = true, pageOpen = true))
    }

    @Test fun putAwayWithNothingOpenTheListStays() {
        // Otherwise the window is an empty page and its toggle went with the list.
        assertFalse(splitListHidden(putAway = true, pageOpen = false))
    }
}
