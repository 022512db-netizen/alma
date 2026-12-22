package me.yetone.alma.support

import org.junit.Assert.*
import org.junit.Test

class ReleaseTagsTest {
    @Test fun parsesAndroidTagsOnly() {
        assertEquals(listOf(2, 4), ReleaseTags.version("android-v2.4"))
        assertEquals(listOf(2, 4, 1), ReleaseTags.version("android-v2.4.1"))
        assertNull(ReleaseTags.version("v0.4.480"))
        assertNull(ReleaseTags.version("ios-v1.69"))
        assertNull(ReleaseTags.version("android-v2.5-beta"))
        assertNull(ReleaseTags.version("android-v"))
        assertNull(ReleaseTags.version("android-v2..4"))
    }

    @Test fun comparesNumerically() {
        assertTrue(ReleaseTags.isNewer("2.10", "2.9"))
        assertTrue(ReleaseTags.isNewer("2.5", "2.4"))
        assertTrue(ReleaseTags.isNewer("2.4.1", "2.4"))
        assertTrue(ReleaseTags.isNewer("2.4", "1.66"))
        assertFalse(ReleaseTags.isNewer("2.4", "2.4"))
        assertFalse(ReleaseTags.isNewer("2.4.0", "2.4"))
        assertFalse(ReleaseTags.isNewer("2.3", "2.4"))
        assertFalse(ReleaseTags.isNewer("junk", "2.4"))
    }

    @Test fun picksNewestAboveCurrent() {
        val tags = listOf("android-v1.66", "android-v2.4", "android-v2.10", "android-v2.9", "v0.4.480", "android-v2.5-rc")
        assertEquals(listOf("android-v2.10", "android-v2.9"), ReleaseTags.newerTags(tags, "2.4"))
        assertEquals(emptyList<String>(), ReleaseTags.newerTags(tags, "2.10"))
    }

    @Test fun readsMatchingRefs() {
        val refs = JsonValue.parse("""[{"ref":"refs/tags/android-v1.66"},{"ref":"refs/tags/android-v2.4"}]""")!!
        assertEquals(listOf("android-v1.66", "android-v2.4"), ReleaseTags.tagsFromRefs(refs))
    }

    @Test fun releasePrefersTheApk() {
        val json = JsonValue.parse(
            """{"tag_name":"android-v2.5","draft":false,"html_url":"https://github.com/yetone/alma-releases/releases/tag/android-v2.5",
               "assets":[{"name":"notes.txt","browser_download_url":"https://x/notes.txt"},
                         {"name":"Alma-2.5.apk","browser_download_url":"https://github.com/yetone/alma-releases/releases/download/android-v2.5/Alma-2.5.apk"}]}""",
        )!!
        assertEquals(
            AppUpdate.Release("2.5", "https://github.com/yetone/alma-releases/releases/download/android-v2.5/Alma-2.5.apk"),
            ReleaseTags.release(json),
        )
    }

    @Test fun releaseFallsBackToThePage() {
        val json = JsonValue.parse("""{"tag_name":"android-v2.5","html_url":"https://example/page","assets":[]}""")!!
        assertEquals(AppUpdate.Release("2.5", "https://example/page"), ReleaseTags.release(json))
    }

    @Test fun skipsDrafts() {
        val json = JsonValue.parse("""{"tag_name":"android-v2.5","draft":true,"html_url":"https://example/page"}""")!!
        assertNull(ReleaseTags.release(json))
    }

    // Discord: fan: GitHub's API turned the check away (60 calls an hour per
    // address), so the site's download buttons are read instead.
    @Test fun readsTheSitesDownloadLinks() {
        val page = """
            <a href="https://github.com/yetone/alma-releases/releases/download/android-v9.07/Alma-9.07.apk" id="hero-android">
            <a href="https://github.com/yetone/alma-releases/releases/download/android-v9.10/Alma-9.10.apk">
            <a href="https://github.com/yetone/alma-releases/releases/download/v0.4.2896/alma-0.4.2896-mac-arm64.dmg">
        """
        val r = ReleaseTags.releaseFromPage(page, "9.06")!!
        assertEquals("9.10", r.version)
        assertEquals("https://github.com/yetone/alma-releases/releases/download/android-v9.10/Alma-9.10.apk", r.url)
        assertTrue(r.isApk)
        assertNull(r.digest)
        assertNull(ReleaseTags.releaseFromPage(page, "9.10"))
        assertNull(ReleaseTags.releaseFromPage("<html></html>", "9.06"))
    }

    // PM-391: the compile profile sits next to the release APK.
    @Test fun profileIsTheApkWithDm() {
        assertEquals(
            "https://github.com/yetone/alma-releases/releases/download/android-v9.43/Alma-9.43.dm",
            ReleaseTags.profileUrl("https://github.com/yetone/alma-releases/releases/download/android-v9.43/Alma-9.43.apk"),
        )
        assertNull(ReleaseTags.profileUrl("https://github.com/yetone/alma-releases/releases/tag/android-v9.43"))
        assertNull(ReleaseTags.profileUrl("https://example.com/Alma-9.43.apk"))
    }

    @Test fun onlyAZipCountsAsAProfile() {
        val zip = byteArrayOf(0x50, 0x4B, 3, 4)
        assertTrue(ReleaseTags.looksLikeProfile(zip, 8_000))
        assertFalse(ReleaseTags.looksLikeProfile("<htm".toByteArray(), 8_000))
        assertFalse(ReleaseTags.looksLikeProfile(zip, 10))
        assertFalse(ReleaseTags.looksLikeProfile(zip, ReleaseTags.PROFILE_MAX + 1))
    }
}
