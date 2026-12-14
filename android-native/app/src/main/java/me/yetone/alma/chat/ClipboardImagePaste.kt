// Native clipboard & keyboard image paste for Android composers (Gboard /
// IME clipboard toolbar, context-menu Paste, Ctrl+V, drag-and-drop).
// Uses Compose Foundation's ReceiveContentListener so IMEs advertise and
// deliver image/* content directly into the composer attachment strip while
// preserving plain-text paste.

package me.yetone.alma.chat

import android.content.ContentResolver
import android.content.Context
import android.net.Uri
import androidx.compose.foundation.content.MediaType
import androidx.compose.foundation.content.ReceiveContentListener
import androidx.compose.foundation.content.consume
import androidx.compose.foundation.content.hasMediaType
import java.io.ByteArrayOutputStream
import java.io.InputStream

object ClipboardImagePaste {
    const val MAX_PASTED_IMAGES = 8
    const val MAX_IMAGE_BYTES = 20 * 1024 * 1024

    /** True when [mime] represents an image MIME type (e.g. `image/png`, `image/heic`). */
    fun isImageMimeType(mime: String?): Boolean {
        val base = mime?.substringBefore(';')?.trim()?.lowercase() ?: return false
        return base.startsWith("image/") && base.length > "image/".length
    }

    /**
     * Whether a URI delivered via an image-capable clip should be opened and
     * checked as an image. Allows explicit image MIME types, unknown (`null`),
     * and generic binary or wildcard types while skipping explicitly non-image
     * types such as `text/plain` or `application/pdf`.
     */
    fun shouldAttemptImageUri(resolvedMime: String?): Boolean {
        if (resolvedMime.isNullOrBlank()) return true
        val base = resolvedMime.substringBefore(';').trim().lowercase()
        return base.startsWith("image/") || base == "*/*" || base == "application/octet-stream"
    }

    /**
     * Reads at most [maxBytes] from [stream]; returns null if empty or if the
     * stream exceeds [maxBytes] so a corrupt/huge provider cannot OOM.
     */
    fun readBoundedBytes(stream: InputStream, maxBytes: Int = MAX_IMAGE_BYTES): ByteArray? {
        if (maxBytes <= 0) return null
        val out = ByteArrayOutputStream()
        val buf = ByteArray(16 * 1024)
        var total = 0
        while (true) {
            val read = stream.read(buf)
            if (read < 0) break
            total += read
            if (total > maxBytes) return null
            out.write(buf, 0, read)
        }
        return if (total == 0) null else out.toByteArray()
    }

    /** Lightweight format signature check (PNG, JPEG, GIF, WebP, BMP, TIFF, HEIC/HEIF/AVIF). */
    fun hasImageMagic(bytes: ByteArray): Boolean {
        if (bytes.size < 4) return false
        // PNG: 89 50 4E 47 0D 0A 1A 0A
        if (bytes.size >= 8 &&
            bytes[0] == 0x89.toByte() && bytes[1] == 0x50.toByte() &&
            bytes[2] == 0x4E.toByte() && bytes[3] == 0x47.toByte() &&
            bytes[4] == 0x0D.toByte() && bytes[5] == 0x0A.toByte() &&
            bytes[6] == 0x1A.toByte() && bytes[7] == 0x0A.toByte()
        ) return true
        // JPEG: FF D8 FF
        if (bytes[0] == 0xFF.toByte() && bytes[1] == 0xD8.toByte() && bytes[2] == 0xFF.toByte()) return true
        // GIF87a / GIF89a
        if (bytes.size >= 6 &&
            bytes[0] == 'G'.code.toByte() && bytes[1] == 'I'.code.toByte() && bytes[2] == 'F'.code.toByte() &&
            bytes[3] == '8'.code.toByte() && (bytes[4] == '7'.code.toByte() || bytes[4] == '9'.code.toByte()) &&
            bytes[5] == 'a'.code.toByte()
        ) return true
        // WebP: RIFF....WEBP
        if (bytes.size >= 12 &&
            bytes[0] == 'R'.code.toByte() && bytes[1] == 'I'.code.toByte() &&
            bytes[2] == 'F'.code.toByte() && bytes[3] == 'F'.code.toByte() &&
            bytes[8] == 'W'.code.toByte() && bytes[9] == 'E'.code.toByte() &&
            bytes[10] == 'B'.code.toByte() && bytes[11] == 'P'.code.toByte()
        ) return true
        // BMP: BM
        if (bytes[0] == 'B'.code.toByte() && bytes[1] == 'M'.code.toByte()) return true
        // TIFF: II*\0 or MM\0*
        if ((bytes[0] == 'I'.code.toByte() && bytes[1] == 'I'.code.toByte() &&
                bytes[2] == 0x2A.toByte() && bytes[3] == 0x00.toByte()) ||
            (bytes[0] == 'M'.code.toByte() && bytes[1] == 'M'.code.toByte() &&
                bytes[2] == 0x00.toByte() && bytes[3] == 0x2A.toByte())
        ) return true
        // ISO-BMFF (HEIC/HEIF/AVIF): ....ftyp(heic|heix|hevc|hevx|mif1|msf1|avif|avis)
        if (bytes.size >= 12 &&
            bytes[4] == 'f'.code.toByte() && bytes[5] == 't'.code.toByte() &&
            bytes[6] == 'y'.code.toByte() && bytes[7] == 'p'.code.toByte()
        ) {
            val brand = String(bytes, 8, 4, Charsets.US_ASCII)
            if (brand in setOf("heic", "heix", "hevc", "hevx", "mif1", "msf1", "avif", "avis")) return true
        }
        return false
    }

    internal data class ExtractionResult<T>(
        val images: List<ByteArray>,
        val consumedIndices: Set<Int>,
        val items: List<T>,
    ) {
        val dropRemaining: Boolean get() = images.isNotEmpty()
    }

    /**
     * Pure extraction core (JVM-testable without Robolectric). Reads image
     * bytes synchronously while temporary IME URI permissions are active.
     */
    internal fun <T> extractImages(
        items: List<T>,
        uriOf: (T) -> String?,
        resolveMime: (String) -> String?,
        openStream: (String) -> InputStream?,
        isDecodable: (ByteArray) -> Boolean,
        maxCount: Int = MAX_PASTED_IMAGES,
        maxBytes: Int = MAX_IMAGE_BYTES,
    ): ExtractionResult<T> {
        val images = ArrayList<ByteArray>()
        val consumed = HashSet<Int>()
        for ((index, item) in items.withIndex()) {
            if (images.size >= maxCount) break
            val uri = uriOf(item) ?: continue
            val resolvedMime = runCatching { resolveMime(uri) }.getOrNull()
            if (!shouldAttemptImageUri(resolvedMime)) continue
            val bytes = runCatching {
                openStream(uri)?.use { readBoundedBytes(it, maxBytes) }
            }.getOrNull() ?: continue
            if (!isDecodable(bytes)) continue
            images.add(bytes)
            consumed.add(index)
        }
        return ExtractionResult(images, consumed, items)
    }

    private fun readImageBytes(resolver: ContentResolver, uri: Uri, maxBytes: Int = MAX_IMAGE_BYTES): ByteArray? =
        runCatching {
            resolver.openInputStream(uri)?.use { readBoundedBytes(it, maxBytes) }
        }.getOrNull()

    /**
     * Creates a Compose [ReceiveContentListener] that extracts clipboard/IME
     * images as raw bytes before returning (so temporary IME URI permissions
     * remain valid), leaving non-image clips untouched for standard text paste.
     */
    fun receiveContentListener(
        context: Context,
        maxCount: Int = MAX_PASTED_IMAGES,
        onImages: (List<ByteArray>) -> Unit,
    ): ReceiveContentListener = ReceiveContentListener { content ->
        if (!content.hasMediaType(MediaType.Image)) return@ReceiveContentListener content
        val resolver = context.contentResolver
        val images = ArrayList<ByteArray>()
        val rest = content.consume { item ->
            if (images.size >= maxCount) return@consume false
            val uri: Uri = item.uri ?: return@consume false
            val resolvedMime = runCatching { resolver.getType(uri) }.getOrNull()
            if (!shouldAttemptImageUri(resolvedMime)) return@consume false
            val bytes = readImageBytes(resolver, uri) ?: return@consume false
            if (!AttachmentImage.isDecodable(bytes)) return@consume false
            images.add(bytes)
            true
        }
        if (images.isEmpty()) return@ReceiveContentListener rest
        // A copied image often carries its file name or URL as text too;
        // the image is what was meant.
        onImages(images)
        null
    }
}
