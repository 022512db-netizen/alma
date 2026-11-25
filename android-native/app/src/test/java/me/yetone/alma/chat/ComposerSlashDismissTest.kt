package me.yetone.alma.chat

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/**
 * Discord (flyingcrp): the "/" list could only be got rid of by deleting
 * the "/". A closed list stays closed while the same "/" is typed after,
 * and a fresh "/" opens it again. As on iOS (ComposerSlashDismissTests).
 */
class ComposerSlashDismissTest {
    @Test fun opensForASlashNobodyClosed() {
        val (trigger, closed) = ComposerTrigger.open("/", null)
        assertEquals(ComposerTrigger.Slash("", 0), trigger)
        assertNull(closed)
    }

    @Test fun closedSlashStaysClosedWhileTypingOn() {
        assertNull(ComposerTrigger.open("/", 0).first)
        val (trigger, closed) = ComposerTrigger.open("/hello", 0)
        assertNull(trigger)
        assertEquals(0, closed)
    }

    @Test fun deletingTheSlashForgetsItSoAFreshOneOpens() {
        val (trigger, closed) = ComposerTrigger.open("", 0)
        assertNull(trigger)
        assertNull(closed)
        assertEquals(ComposerTrigger.Slash("", 0), ComposerTrigger.open("/", closed).first)
    }

    @Test fun aNewSlashLaterInTheDraftOpens() {
        assertEquals(ComposerTrigger.Slash("", 3), ComposerTrigger.open("/x /", 0).first)
    }

    @Test fun anAtRunIsNotAffected() {
        assertEquals(ComposerTrigger.At("ab", 0), ComposerTrigger.open("@ab", 0).first)
    }
}
