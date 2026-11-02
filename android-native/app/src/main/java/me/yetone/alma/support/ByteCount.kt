// `ByteCountFormatter.string(fromByteCount:countStyle: .file)` as en_US
// prints it: decimal units, "Zero KB", "1 byte", "39 bytes", whole KB,
// one place for MB, two for GB and up. Android's formatShortFileSize says
// "39 B" / "1.5 kB" instead.

package me.yetone.alma.support

import java.math.BigDecimal
import java.math.RoundingMode

object ByteCount {
    fun file(bytes: Long): String {
        if (bytes == 0L) return "Zero KB"
        if (bytes < 0) return "-" + file(-bytes)
        if (bytes == 1L) return "1 byte"
        if (bytes < 1000) return "$bytes bytes"
        val units = listOf("KB" to 0, "MB" to 1, "GB" to 2, "TB" to 2, "PB" to 2)
        var value = bytes / 1000.0
        var i = 0
        // Moves up a unit once the rounded figure would read 1,000.
        while (i < units.lastIndex && round(value, units[i].second) >= BigDecimal(1000)) { value /= 1000.0; i++ }
        val (unit, places) = units[i]
        val n = round(value, places).stripTrailingZeros().let { if (it.scale() < 0) it.setScale(0) else it }
        return "${grouped(n)} $unit"
    }

    private fun round(v: Double, places: Int) = BigDecimal(v).setScale(places, RoundingMode.HALF_EVEN)

    private fun grouped(n: BigDecimal): String {
        val s = n.toPlainString()
        val int = s.substringBefore('.')
        val frac = s.substringAfter('.', "")
        val g = int.reversed().chunked(3).joinToString(",").reversed()
        return if (frac.isEmpty()) g else "$g.$frac"
    }
}
