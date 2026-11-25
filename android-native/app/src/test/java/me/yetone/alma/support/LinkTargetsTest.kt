package me.yetone.alma.support

import org.junit.Assert.*
import org.junit.Test

class LinkTargetsTest {
    @Test fun webAndAppLinksOpenAsWritten() {
        assertEquals("https://alma.now/a?b=1#c", LinkTargets.target("https://alma.now/a?b=1#c"))
        assertEquals("alma://thread/abc", LinkTargets.target(" alma://thread/abc "))
        assertEquals("mailto:a@b.c", LinkTargets.target("mailto:a@b.c"))
        assertEquals("HTTPS://Alma.now", LinkTargets.target("HTTPS://Alma.now"))
    }

    @Test fun aBareWwwAddressGetsHttps() {
        assertEquals("https://www.alma.now", LinkTargets.target("www.alma.now"))
    }

    @Test fun whatThePhoneCannotOpenIsLeftAlone() {
        // file:// on Android 7+ throws FileUriExposedException from startActivity.
        assertNull(LinkTargets.target("file:///Users/me/report.html"))
        assertNull(LinkTargets.target("FILE:///tmp/x"))
        assertNull(LinkTargets.target("/Users/me/report.html"))
        assertNull(LinkTargets.target("src/app.ts"))
        assertNull(LinkTargets.target(""))
        assertNull(LinkTargets.target("#heading"))
    }
}
