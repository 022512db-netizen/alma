package me.yetone.alma.networking

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test

/** A whole answer through the tunnel may come gzipped (`x-alma-gzip: 1`);
 *  the caller sees it as the server wrote it. iOS RelayBackend does the same. */
class RelayGzipTest {
    private fun gzip(b: ByteArray): ByteArray {
        val out = java.io.ByteArrayOutputStream()
        java.util.zip.GZIPOutputStream(out).use { it.write(b) }
        return out.toByteArray()
    }

    @Test fun unpacksGzip() {
        val page = "{\"items\":[1,2,3]}".repeat(200).toByteArray()
        val packed = gzip(page)
        val r = RelayBackend.unpacked(HttpResponse(200, mapOf("content-type" to "application/json", "content-encoding" to "gzip", "content-length" to packed.size.toString()), packed))
        assertArrayEquals(page, r.body)
        assertNull(r.headers["content-encoding"])
        assertNull(r.headers["content-length"])
        assertEquals("application/json", r.headers["content-type"])
    }

    @Test fun leavesPlainAnswers() {
        val r = HttpResponse(200, mapOf("content-type" to "application/json"), "{}".toByteArray())
        assertSame(r, RelayBackend.unpacked(r))
    }
}
