package me.yetone.alma.chat

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.ByteArrayInputStream

class ClipboardImagePasteTest {
    private val pngHeader = byteArrayOf(
        0x89.toByte(), 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00,
    )
    private val jpegHeader = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0xE0.toByte())
    private val gifHeader = "GIF89a\u0001\u0000".toByteArray(Charsets.US_ASCII)
    private val webpHeader = "RIFF\u0010\u0000\u0000\u0000WEBP".toByteArray(Charsets.US_ASCII)
    private val heicHeader = byteArrayOf(
        0x00, 0x00, 0x00, 0x18,
        'f'.code.toByte(), 't'.code.toByte(), 'y'.code.toByte(), 'p'.code.toByte(),
        'h'.code.toByte(), 'e'.code.toByte(), 'i'.code.toByte(), 'c'.code.toByte(),
    )
    private val tiffHeader = byteArrayOf('I'.code.toByte(), 'I'.code.toByte(), 0x2A, 0x00)

    @Test
    fun recognizesImageMimeTypes() {
        assertTrue(ClipboardImagePaste.isImageMimeType("image/png"))
        assertTrue(ClipboardImagePaste.isImageMimeType("image/jpeg"))
        assertTrue(ClipboardImagePaste.isImageMimeType("IMAGE/HEIC"))
        assertTrue(ClipboardImagePaste.isImageMimeType("image/webp; charset=binary"))
        assertTrue(ClipboardImagePaste.isImageMimeType("image/*"))
        assertFalse(ClipboardImagePaste.isImageMimeType("image/"))
        assertFalse(ClipboardImagePaste.isImageMimeType("text/plain"))
        assertFalse(ClipboardImagePaste.isImageMimeType("application/pdf"))
        assertFalse(ClipboardImagePaste.isImageMimeType(null))
        assertFalse(ClipboardImagePaste.isImageMimeType(""))
    }

    @Test
    fun filtersAttemptableImageUriMimeTypes() {
        assertTrue(ClipboardImagePaste.shouldAttemptImageUri("image/png"))
        assertTrue(ClipboardImagePaste.shouldAttemptImageUri("image/heic"))
        assertTrue(ClipboardImagePaste.shouldAttemptImageUri(null))
        assertTrue(ClipboardImagePaste.shouldAttemptImageUri(""))
        assertTrue(ClipboardImagePaste.shouldAttemptImageUri("*/*"))
        assertTrue(ClipboardImagePaste.shouldAttemptImageUri("application/octet-stream"))
        assertFalse(ClipboardImagePaste.shouldAttemptImageUri("text/plain"))
        assertFalse(ClipboardImagePaste.shouldAttemptImageUri("application/pdf"))
        assertFalse(ClipboardImagePaste.shouldAttemptImageUri("video/mp4"))
    }

    @Test
    fun readsBoundedBytesSafely() {
        val sample = ByteArray(128) { it.toByte() }
        assertArrayEquals(sample, ClipboardImagePaste.readBoundedBytes(ByteArrayInputStream(sample), maxBytes = 128))
        assertNull(ClipboardImagePaste.readBoundedBytes(ByteArrayInputStream(sample), maxBytes = 127))
        assertNull(ClipboardImagePaste.readBoundedBytes(ByteArrayInputStream(ByteArray(0)), maxBytes = 128))
    }

    @Test
    fun detectsImageFormatSignatures() {
        assertTrue(ClipboardImagePaste.hasImageMagic(pngHeader))
        assertTrue(ClipboardImagePaste.hasImageMagic(jpegHeader))
        assertTrue(ClipboardImagePaste.hasImageMagic(gifHeader))
        assertTrue(ClipboardImagePaste.hasImageMagic(webpHeader))
        assertTrue(ClipboardImagePaste.hasImageMagic(heicHeader))
        assertTrue(ClipboardImagePaste.hasImageMagic(tiffHeader))
        assertFalse(ClipboardImagePaste.hasImageMagic("plain text".toByteArray()))
        assertFalse(ClipboardImagePaste.hasImageMagic(byteArrayOf(0x01, 0x02)))
    }

    private data class FakeItem(val uri: String? = null, val text: String? = null)

    @Test
    fun extractsImageAndDropsCompanionText() {
        val items = listOf(
            FakeItem(uri = "content://ime/screenshot.png", text = "screenshot.png"),
            FakeItem(text = "ignored companion label"),
        )
        val result = ClipboardImagePaste.extractImages(
            items = items,
            uriOf = { it.uri },
            resolveMime = { "image/png" },
            openStream = { ByteArrayInputStream(pngHeader) },
            isDecodable = ClipboardImagePaste::hasImageMagic,
        )
        assertEquals(1, result.images.size)
        assertArrayEquals(pngHeader, result.images[0])
        assertEquals(setOf(0), result.consumedIndices)
        assertTrue(result.dropRemaining)
    }

    @Test
    fun preservesPlainTextClipWhenNoImagesPresent() {
        val items = listOf(FakeItem(text = "hello world"))
        val result = ClipboardImagePaste.extractImages(
            items = items,
            uriOf = { it.uri },
            resolveMime = { null },
            openStream = { null },
            isDecodable = ClipboardImagePaste::hasImageMagic,
        )
        assertTrue(result.images.isEmpty())
        assertTrue(result.consumedIndices.isEmpty())
        assertFalse(result.dropRemaining)
    }

    @Test
    fun skipsNonImageMimeAndUndecodableAndOversizedStreams() {
        var pdfOpened = false
        val items = listOf(
            FakeItem(uri = "content://docs/report.pdf"),
            FakeItem(uri = "content://ime/corrupt.png"),
            FakeItem(uri = "content://ime/huge.png"),
            FakeItem(uri = "content://ime/valid.heic"),
        )
        val result = ClipboardImagePaste.extractImages(
            items = items,
            uriOf = { it.uri },
            resolveMime = { uri ->
                when (uri) {
                    "content://docs/report.pdf" -> "application/pdf"
                    "content://ime/valid.heic" -> "image/heic"
                    else -> "image/png"
                }
            },
            openStream = { uri ->
                when (uri) {
                    "content://docs/report.pdf" -> {
                        pdfOpened = true
                        ByteArrayInputStream("%PDF-1.7".toByteArray())
                    }
                    "content://ime/corrupt.png" -> ByteArrayInputStream("not-an-image".toByteArray())
                    "content://ime/huge.png" -> ByteArrayInputStream(pngHeader + ByteArray(64))
                    "content://ime/valid.heic" -> ByteArrayInputStream(heicHeader)
                    else -> null
                }
            },
            isDecodable = ClipboardImagePaste::hasImageMagic,
            maxBytes = 32,
        )
        assertFalse("non-image PDF URI should not even be opened", pdfOpened)
        assertEquals(1, result.images.size)
        assertArrayEquals(heicHeader, result.images[0])
        assertEquals(setOf(3), result.consumedIndices)
    }

    @Test
    fun capsExtractedImagesAtMaxCountInOrder() {
        val items = listOf(
            FakeItem(uri = "content://ime/1"),
            FakeItem(uri = "content://ime/2"),
            FakeItem(uri = "content://ime/3"),
        )
        val payloads = mapOf(
            "content://ime/1" to pngHeader,
            "content://ime/2" to jpegHeader,
            "content://ime/3" to webpHeader,
        )
        val result = ClipboardImagePaste.extractImages(
            items = items,
            uriOf = { it.uri },
            resolveMime = { "image/*" },
            openStream = { uri -> payloads[uri]?.let(::ByteArrayInputStream) },
            isDecodable = ClipboardImagePaste::hasImageMagic,
            maxCount = 2,
        )
        assertEquals(2, result.images.size)
        assertNotNull(result.images[0])
        assertArrayEquals(pngHeader, result.images[0])
        assertArrayEquals(jpegHeader, result.images[1])
        assertEquals(setOf(0, 1), result.consumedIndices)
    }
}
