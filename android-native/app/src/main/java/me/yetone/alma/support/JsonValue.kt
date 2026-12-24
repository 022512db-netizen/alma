// A tolerant JSON tree, the port of Support/JSONValue.swift. The chat API's
// message parts are heterogeneous (tool inputs/outputs are arbitrary), so
// models decode into this rather than fighting a typed schema.

package me.yetone.alma.support

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.doubleOrNull
import java.time.Instant
import java.time.OffsetDateTime
import java.time.format.DateTimeFormatter

sealed class JsonValue {
    data object Null : JsonValue()
    data class Bool(val value: Boolean) : JsonValue()
    data class Num(val value: Double) : JsonValue()
    data class Str(val value: String) : JsonValue()
    data class Arr(val value: List<JsonValue>) : JsonValue()
    data class Obj(val value: Map<String, JsonValue>) : JsonValue()

    operator fun get(key: String): JsonValue? = (this as? Obj)?.value?.get(key)
    operator fun get(index: Int): JsonValue? = (this as? Arr)?.value?.getOrNull(index)

    val string: String? get() = (this as? Str)?.value
    val double: Double? get() = (this as? Num)?.value
    val int: Int? get() = double?.toInt()
    val long: Long? get() = double?.toLong()
    val bool: Boolean?
        get() = when (this) {
            is Bool -> value
            is Num -> value != 0.0
            is Str -> value == "true"
            else -> null
        }
    val array: List<JsonValue>? get() = (this as? Arr)?.value
    val obj: Map<String, JsonValue>? get() = (this as? Obj)?.value
    val isNull: Boolean get() = this is Null
    /** Whether JavaScript, and so the server, takes it as on: a missing,
     *  null, false, 0 or "" one is off. */
    val truthy: Boolean
        get() = when (this) {
            Null -> false
            is Bool -> value
            is Num -> value != 0.0 && !value.isNaN()
            is Str -> value.isNotEmpty()
            is Arr, is Obj -> true
        }

    /** Compact JSON text, slashes unescaped (like `.withoutEscapingSlashes`). */
    val text: String get() = StringBuilder().also { write(it) }.toString()
    val prettyText: String get() = pretty.encodeToString(JsonElement.serializer(), sortKeys(toElement()))
    fun encoded(): ByteArray = text.toByteArray(Charsets.UTF_8)

    /** Shallow merge for objects; other values are replaced. */
    fun merging(other: JsonValue): JsonValue {
        val a = (this as? Obj)?.value ?: return other
        val b = (other as? Obj)?.value ?: return other
        return Obj(a + b)
    }

    /** The same text as [toElement]'s, written straight out: building that
     *  second tree first was most of what saving a chat cost. */
    private fun write(out: StringBuilder) {
        when (this) {
            Null -> out.append("null")
            is Bool -> out.append(value)
            is Num -> if (value == Math.rint(value) && Math.abs(value) < 1e15) out.append(value.toLong()) else out.append(value)
            is Str -> quote(value, out)
            is Arr -> {
                out.append('[')
                for (i in value.indices) {
                    if (i > 0) out.append(',')
                    value[i].write(out)
                }
                out.append(']')
            }
            is Obj -> {
                out.append('{')
                var first = true
                for ((k, v) in value) {
                    if (first) first = false else out.append(',')
                    quote(k, out)
                    out.append(':')
                    v.write(out)
                }
                out.append('}')
            }
        }
    }

    fun toElement(): JsonElement = when (this) {
        Null -> JsonNull
        is Bool -> JsonPrimitive(value)
        is Num -> if (value == Math.rint(value) && Math.abs(value) < 1e15) JsonPrimitive(value.toLong()) else JsonPrimitive(value)
        is Str -> JsonPrimitive(value)
        is Arr -> JsonArray(value.map { it.toElement() })
        is Obj -> JsonObject(value.mapValues { it.value.toElement() })
    }

    companion object {
        private val lenient = Json { isLenient = true; ignoreUnknownKeys = true }
        private val pretty = Json { prettyPrint = true }

        private fun quote(s: String, out: StringBuilder) {
            out.append('"')
            var from = 0
            for (i in s.indices) {
                val c = s[i]
                if (c >= ' ' && c != '"' && c != '\\') continue
                out.append(s, from, i)
                from = i + 1
                when (c) {
                    '"' -> out.append("\\\"")
                    '\\' -> out.append("\\\\")
                    '\n' -> out.append("\\n")
                    '\t' -> out.append("\\t")
                    '\r' -> out.append("\\r")
                    '\b' -> out.append("\\b")
                    '\u000c' -> out.append("\\f")
                    else -> out.append("\\u00").append(HEX[c.code shr 4]).append(HEX[c.code and 15])
                }
            }
            out.append(s, from, s.length).append('"')
        }

        private const val HEX = "0123456789abcdef"

        fun parse(text: String): JsonValue? = JsonReader(text).read() ?: parseLenient(text)

        /** What isn't quite JSON (bare words, unquoted keys), and the measure [JsonReader] is tested against. */
        internal fun parseLenient(text: String): JsonValue? = try {
            from(lenient.parseToJsonElement(text))
        } catch (_: Throwable) {
            null
        }

        fun parse(bytes: ByteArray): JsonValue? = parse(String(bytes, Charsets.UTF_8))

        fun from(e: JsonElement): JsonValue = when (e) {
            is JsonNull -> Null
            is JsonPrimitive -> when {
                e.isString -> Str(e.content)
                e.booleanOrNull != null -> Bool(e.booleanOrNull!!)
                e.doubleOrNull != null -> Num(e.doubleOrNull!!)
                else -> Str(e.content)
            }
            is JsonArray -> Arr(e.map { from(it) })
            is JsonObject -> Obj(e.mapValues { from(it.value) })
        }

        fun of(vararg pairs: Pair<String, Any?>): JsonValue = Obj(pairs.associate { it.first to wrap(it.second) })

        /** Kotlin values to JSON: null, Boolean, Number, String, List, Map, JsonValue. */
        fun wrap(v: Any?): JsonValue = when (v) {
            null -> Null
            is JsonValue -> v
            is Boolean -> Bool(v)
            is Number -> Num(v.toDouble())
            is String -> Str(v)
            is List<*> -> Arr(v.map { wrap(it) })
            is Array<*> -> Arr(v.map { wrap(it) })
            is Map<*, *> -> Obj(v.entries.associate { it.key.toString() to wrap(it.value) })
            else -> Str(v.toString())
        }

        private fun sortKeys(e: JsonElement): JsonElement = when (e) {
            is JsonObject -> JsonObject(e.toSortedMap().mapValues { sortKeys(it.value) })
            is JsonArray -> JsonArray(e.map { sortKeys(it) })
            else -> e
        }
    }
}

fun String.toJson(): JsonValue = JsonValue.Str(this)

/** Parse the server's ISO-8601 strings (with or without fractional seconds). */
object Iso {
    fun parse(s: String?): Instant? {
        if (s == null) return null
        return try {
            Instant.parse(s)
        } catch (_: Throwable) {
            try {
                OffsetDateTime.parse(s, DateTimeFormatter.ISO_OFFSET_DATE_TIME).toInstant()
            } catch (_: Throwable) {
                null
            }
        }
    }

    fun format(i: Instant): String = DateTimeFormatter.ISO_INSTANT.format(i)
}
