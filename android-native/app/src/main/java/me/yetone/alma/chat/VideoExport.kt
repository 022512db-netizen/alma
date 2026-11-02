// A video picked from the library, made sendable: re-encoded as an MP4 at a
// size the link and the computer can take (a phone's 4K HEVC runs to
// hundreds of MB a minute), with a still for the attachment chip. Port of
// Chat/VideoExport.swift; Media3 Transformer stands in for
// AVAssetExportSession.

package me.yetone.alma.chat

import android.content.Context
import android.graphics.Bitmap
import android.media.MediaMetadataRetriever
import android.net.Uri
import android.provider.OpenableColumns
import androidx.annotation.OptIn
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import androidx.media3.effect.Presentation
import androidx.media3.transformer.Composition
import androidx.media3.transformer.EditedMediaItem
import androidx.media3.transformer.Effects
import androidx.media3.transformer.ExportException
import androidx.media3.transformer.ExportResult
import androidx.media3.transformer.Transformer
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import java.io.File
import java.util.UUID
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt

class ExportedVideo(
    val file: File,
    /** The original's name with an .mp4 extension, e.g. VID_1234.mp4. */
    val name: String,
    val bytes: Long,
    val thumbnail: Bitmap?,
) {
    /** Removes the temporary files once the video is sent or dropped. */
    fun discard() { file.parentFile?.deleteRecursively() }
}

class VideoExportError(message: String) : Exception(message)

object VideoExport {
    /** The frame boxes of the iOS presets, long side × short side. */
    enum class Preset(val long: Int, val short: Int) {
        P1280x720(1280, 720),
        P960x540(960, 540),
        MediumQuality(480, 360),
    }

    /** `preset` caps the frame size; a smaller original keeps its own. */
    @OptIn(UnstableApi::class)
    suspend fun mp4(context: Context, uri: Uri, preset: Preset = Preset.P1280x720): ExportedVideo {
        val resolver = context.contentResolver
        val (base, size) = withContext(Dispatchers.IO) {
            val display = runCatching {
                resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
                    if (c.moveToFirst()) c.getString(0) else null
                }
            }.getOrNull() ?: "video"
            val size = runCatching {
                val r = MediaMetadataRetriever()
                try {
                    r.setDataSource(context, uri)
                    val w = r.extractMetadata(MediaMetadataRetriever.METADATA_KEY_VIDEO_WIDTH)?.toIntOrNull()
                    val h = r.extractMetadata(MediaMetadataRetriever.METADATA_KEY_VIDEO_HEIGHT)?.toIntOrNull()
                    val rot = r.extractMetadata(MediaMetadataRetriever.METADATA_KEY_VIDEO_ROTATION)?.toIntOrNull() ?: 0
                    if (w == null || h == null) null else if (rot % 180 != 0) h to w else w to h
                } finally { r.release() }
            }.getOrNull()
            display.substringBeforeLast('.').ifEmpty { "video" } to size
        }
        val (w, h) = size ?: throw VideoExportError("Couldn't read the video.")
        val name = "$base.mp4"
        val dir = File(context.cacheDir, "picked-${UUID.randomUUID()}").apply { mkdirs() }
        val out = File(dir, "export-$name")
        // Fit the frame (as shown, after rotation) inside the preset's box, turned the same way.
        val (boxW, boxH) = if (w >= h) preset.long to preset.short else preset.short to preset.long
        val scale = min(1f, min(boxW.toFloat() / w, boxH.toFloat() / h))
        val effects = if (scale < 1f) {
            val tw = ((w * scale / 2).roundToInt() * 2).coerceAtLeast(2)
            val th = ((h * scale / 2).roundToInt() * 2).coerceAtLeast(2)
            Effects(emptyList(), listOf(Presentation.createForWidthAndHeight(tw, th, Presentation.LAYOUT_SCALE_TO_FIT)))
        } else Effects.EMPTY
        try {
            val item = EditedMediaItem.Builder(MediaItem.fromUri(uri)).setEffects(effects).build()
            // Transformer runs on a thread with a Looper; the main one will do.
            withContext(Dispatchers.Main) {
                suspendCancellableCoroutine { cont ->
                    val transformer = Transformer.Builder(context)
                        .setVideoMimeType(MimeTypes.VIDEO_H264)
                        .setAudioMimeType(MimeTypes.AUDIO_AAC)
                        .addListener(object : Transformer.Listener {
                            override fun onCompleted(composition: Composition, exportResult: ExportResult) {
                                if (cont.isActive) cont.resume(Unit)
                            }
                            override fun onError(composition: Composition, exportResult: ExportResult, exportException: ExportException) {
                                if (cont.isActive) cont.resumeWithException(VideoExportError("This video can't be converted."))
                            }
                        })
                        .build()
                    cont.invokeOnCancellation { transformer.cancel() }
                    transformer.start(item, out.path)
                }
            }
            return withContext(Dispatchers.IO) { ExportedVideo(out, name, out.length(), still(out)) }
        } catch (e: Throwable) {
            dir.deleteRecursively()
            throw e
        }
    }

    private fun still(file: File): Bitmap? = runCatching {
        val r = MediaMetadataRetriever()
        try {
            r.setDataSource(file.path)
            r.getFrameAtTime(0)?.let { f ->
                val scale = 384f / max(f.width, f.height).coerceAtLeast(1)
                if (scale >= 1f) f else Bitmap.createScaledBitmap(f, (f.width * scale).roundToInt().coerceAtLeast(1), (f.height * scale).roundToInt().coerceAtLeast(1), true)
            }
        } finally { r.release() }
    }.getOrNull()
}
