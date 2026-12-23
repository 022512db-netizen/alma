package me.yetone.alma.support

/**
 * Reads plain JSON text straight into [JsonValue]s. Every answer and every
 * live event goes through here, a streaming reply's many times a second and
 * a chat list of over a megabyte whenever it changed, so it makes the tree
 * once: no second tree of another library's, no string per repeated key, no
 * hash table per small object.
 *
 * Text it can't vouch for (a bare word, a trailing comma, `01`) makes [read]
 * null, and [JsonValue.parse] asks the lenient reader instead.
 */
internal class JsonReader(private val s: String) {
    private var i = 0

    /** Where the next backslash is, at or after [i] once asked ([Int.MAX_VALUE]: none left). */
    private var slash = -1

    /** Values read so far of the arrays and objects still open. */
    private var stack = arrayOfNulls<Any>(16)
    private var top = 0

    /** The keys met, in a text long enough to repeat them. */
    private val keys = if (s.length > 1_024) arrayOfNulls<String>(KEYS) else null

    fun read(): JsonValue? = try {
        val v = value(0)
        skip()
        if (i == s.length) v else null
    } catch (_: NotPlain) {
        null
    }

    private fun value(depth: Int): JsonValue {
        skip()
        return when (val c = at(i)) {
            '"' -> JsonValue.Str(string(false))
            '{' -> obj(depth)
            '[' -> arr(depth)
            't' -> word("true", TRUE)
            'f' -> word("false", FALSE)
            'n' -> word("null", JsonValue.Null)
            else -> if (c == '-' || c in '0'..'9') number() else throw NotPlain
        }
    }

    private fun obj(depth: Int): JsonValue {
        if (depth >= DEEPEST) throw NotPlain
        i++
        skip()
        if (at(i) == '}') {
            i++
            return EMPTY_OBJ
        }
        val base = top
        while (true) {
            skip()
            if (at(i) != '"') throw NotPlain
            val key = string(true)
            skip()
            if (at(i) != ':') throw NotPlain
            i++
            val v = value(depth + 1)
            // A key said twice keeps its place and takes the later value.
            var k = base
            while (k < top && stack[k] != key) k += 2
            if (k < top) stack[k + 1] = v else {
                push(key)
                push(v)
            }
            skip()
            when (at(i++)) {
                ',' -> continue
                '}' -> break
                else -> throw NotPlain
            }
        }
        val count = (top - base) / 2
        val map: Map<String, JsonValue> = if (count <= SmallMap.MOST) SmallMap(stack.copyOfRange(base, top)) else {
            LinkedHashMap<String, JsonValue>(count * 4 / 3 + 1).also { m ->
                for (k in base until top step 2) m[stack[k] as String] = stack[k + 1] as JsonValue
            }
        }
        drop(base)
        return JsonValue.Obj(map)
    }

    private fun arr(depth: Int): JsonValue {
        if (depth >= DEEPEST) throw NotPlain
        i++
        skip()
        if (at(i) == ']') {
            i++
            return EMPTY_ARR
        }
        val base = top
        while (true) {
            push(value(depth + 1))
            skip()
            when (at(i++)) {
                ',' -> continue
                ']' -> break
                else -> throw NotPlain
            }
        }
        val out = arrayOfNulls<JsonValue>(top - base)
        System.arraycopy(stack, base, out, 0, out.size)
        drop(base)
        @Suppress("UNCHECKED_CAST")
        return JsonValue.Arr((out as Array<JsonValue>).asList())
    }

    private fun push(v: Any) {
        if (top == stack.size) stack = stack.copyOf(top * 2)
        stack[top++] = v
    }

    private fun drop(base: Int) {
        java.util.Arrays.fill(stack, base, top, null)
        top = base
    }

    /** The string whose opening quote [i] is on. */
    private fun string(key: Boolean): String {
        val start = i + 1
        val end = s.indexOf('"', start)
        if (end < 0) throw NotPlain
        if (slash < start) slash = s.indexOf('\\', start).let { if (it < 0) Int.MAX_VALUE else it }
        if (slash < end) return escaped(start)
        i = end + 1
        if (start == end) return ""
        return if (key) known(start, end) else s.substring(start, end)
    }

    /** A key as the same string each time it comes up. */
    private fun known(start: Int, end: Int): String {
        val keys = keys ?: return s.substring(start, end)
        val n = end - start
        val at = (s[start].code * 31 + s[end - 1].code * 7 + n) and (KEYS - 1)
        keys[at]?.let { if (it.length == n && s.startsWith(it, start)) return it }
        return s.substring(start, end).also { keys[at] = it }
    }

    private fun escaped(start: Int): String {
        val b = StringBuilder()
        var from = start
        var j = slash
        while (true) {
            // j: the next backslash or the closing quote.
            b.append(s, from, j)
            if (s[j] == '"') break
            var next = j + 2
            when (at(j + 1)) {
                '"' -> b.append('"')
                '\\' -> b.append('\\')
                '/' -> b.append('/')
                'n' -> b.append('\n')
                't' -> b.append('\t')
                'r' -> b.append('\r')
                'b' -> b.append('\b')
                'f' -> b.append('\u000C')
                'u' -> {
                    b.append(((hex(j + 2) shl 12) or (hex(j + 3) shl 8) or (hex(j + 4) shl 4) or hex(j + 5)).toChar())
                    next = j + 6
                }
                else -> throw NotPlain
            }
            from = next
            j = next
            while (true) {
                val c = at(j)
                if (c == '"' || c == '\\') break
                j++
            }
        }
        i = j + 1
        return b.toString()
    }

    private fun hex(at: Int): Int = when (val c = at(at)) {
        in '0'..'9' -> c - '0'
        in 'a'..'f' -> c - 'a' + 10
        in 'A'..'F' -> c - 'A' + 10
        else -> throw NotPlain
    }

    private fun number(): JsonValue {
        val start = i
        val minus = s[i] == '-'
        if (minus) i++
        val first = i
        var n = 0L
        while (i < s.length && s[i] in '0'..'9') n = n * 10 + (s[i++] - '0')
        val digits = i - first
        if (digits == 0 || (digits > 1 && s[first] == '0')) throw NotPlain
        var whole = digits <= 15
        if (i < s.length && s[i] == '.') {
            whole = false
            i++
            digits()
        }
        if (i < s.length && (s[i] == 'e' || s[i] == 'E')) {
            whole = false
            i++
            if (i < s.length && (s[i] == '+' || s[i] == '-')) i++
            digits()
        }
        if (whole) return JsonValue.Num(if (minus) -n.toDouble() else n.toDouble())
        return JsonValue.Num(java.lang.Double.parseDouble(s.substring(start, i)))
    }

    private fun digits() {
        val from = i
        while (i < s.length && s[i] in '0'..'9') i++
        if (i == from) throw NotPlain
    }

    private fun word(w: String, v: JsonValue): JsonValue {
        if (!s.startsWith(w, i)) throw NotPlain
        i += w.length
        return v
    }

    private fun skip() {
        while (i < s.length) {
            val c = s[i]
            if (c != ' ' && c != '\n' && c != '\r' && c != '\t') return
            i++
        }
    }

    private fun at(at: Int): Char = if (at < s.length) s[at] else throw NotPlain

    private object NotPlain : RuntimeException(null, null, false, false) {
        private fun readResolve(): Any = NotPlain
    }

    private companion object {
        const val KEYS = 256

        /** Deeper than anything the computer sends; past it the lenient reader decides. */
        const val DEEPEST = 200
        val TRUE = JsonValue.Bool(true)
        val FALSE = JsonValue.Bool(false)
        val EMPTY_OBJ = JsonValue.Obj(emptyMap())
        val EMPTY_ARR = JsonValue.Arr(emptyList())
    }
}

/**
 * This object without the fields that say nothing: null, an empty list or
 * object, and the [flags] that are false. A chat's row has 22 fields and
 * says something in six or seven of them, two thousand rows at a time.
 */
internal fun JsonValue.Obj.saying(flags: Set<String>): JsonValue.Obj {
    fun says(key: String, v: JsonValue) = when (v) {
        JsonValue.Null -> false
        is JsonValue.Bool -> v.value || key !in flags
        is JsonValue.Arr -> v.value.isNotEmpty()
        is JsonValue.Obj -> v.value.isNotEmpty()
        else -> true
    }
    val n = value.entries.count { says(it.key, it.value) }
    if (n == value.size) return this
    if (n > SmallMap.MOST) return JsonValue.Obj(value.filter { says(it.key, it.value) })
    val kv = arrayOfNulls<Any>(n * 2)
    var k = 0
    for ((key, v) in value) if (says(key, v)) {
        kv[k++] = key
        kv[k++] = v
    }
    return JsonValue.Obj(SmallMap(kv))
}

/** A few keys and their values side by side, in order: what most JSON
 *  objects are, in a quarter of a hash map's memory. */
private class SmallMap(private val kv: Array<Any?>) : AbstractMap<String, JsonValue>() {
    override val size get() = kv.size / 2

    private fun at(key: Any?): Int {
        var k = 0
        while (k < kv.size) {
            if (kv[k] == key) return k
            k += 2
        }
        return -1
    }

    override fun containsKey(key: String) = at(key) >= 0
    override fun get(key: String): JsonValue? = at(key).let { if (it < 0) null else kv[it + 1] as JsonValue }

    override val entries: Set<Map.Entry<String, JsonValue>> get() = Entries()

    private inner class Entries : AbstractSet<Map.Entry<String, JsonValue>>() {
        override val size get() = kv.size / 2
        override fun iterator() = object : Iterator<Map.Entry<String, JsonValue>> {
            private var k = 0
            override fun hasNext() = k < kv.size
            override fun next(): Map.Entry<String, JsonValue> {
                if (k >= kv.size) throw NoSuchElementException()
                val e = java.util.AbstractMap.SimpleImmutableEntry(kv[k] as String, kv[k + 1] as JsonValue)
                k += 2
                return e
            }
        }
    }

    companion object {
        const val MOST = 16
    }
}
