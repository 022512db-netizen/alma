package me.yetone.alma.support

import kotlinx.coroutines.runBlocking
import me.yetone.alma.networking.HttpResponse
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.random.Random

class JsonReaderTest {
    /** Both readers' answer to [text], which must be the same. */
    private fun both(text: String): JsonValue? {
        val lenient = JsonValue.parseLenient(text)
        assertEquals(text, lenient, JsonValue.parse(text))
        JsonReader(text).read()?.let { assertEquals(text, lenient, it) }
        return lenient
    }

    @Test
    fun plainJsonIsReadDirectly() {
        for (t in listOf(
            "null", "true", "false", "0", "-0", "7", "-12", "3.25", "-0.5", "1e3", "1E-2", "2.5e+4", "1735000000000", "999999999999999",
            "1234567890123456789", "1e400", "\"\"", "\"a\"", "\"0\"", "\"true\"", "\"null\"", "[]", "{}", " [ ] ", "{ }", "[[],{}]",
            """{"a":1,"b":[true,null,"x"],"c":{"d":{}}}""", "\n{\t\"a\" :\r\n1 , \"b\": 2 }\n",
            """"q\"b\\s\/n\nt\tr\rb\bf\fu\u4e2d\uD83D\ude00 end"""", """"\\"""", """"\""""", """"a\\\\"""", """["\\","\"","x"]""",
            "\"中文 — 😀\"", "\"a\nb\"", """{"a":1,"b":2,"a":3}""", """{"":0}""", """{"k\n":1,"k\n":2}""",
        )) {
            assertNotNull(t, JsonReader(t).read())
            both(t)
        }
    }

    @Test
    fun whatIsNotPlainGoesToTheLenientReader() {
        for (t in listOf(
            "", " ", "{", "[", "[1", "[1,", "[1,]", "{\"a\"", "{\"a\":", "{\"a\":1", "{\"a\":1,}", "{,}", "[,]", "\"", "\"a", "\"a\\", "\"a\\\"", "\"\\u12\"", "\"\\u12", "\"\\x\"",
            "01", "-", "1.", ".5", "1e", "+1", "NaN", "Infinity", "tru", "truex", "nul", "abc", "{a:1}", "{'a':1}", "[a,b]", "1 2", "{} {}", "[1 2]", "{\"a\" 1}", "[1}", "// c", "0x10", "1f", "1d",
        )) {
            assertNull(t, JsonReader(t).read())
            both(t)
        }
    }

    @Test
    fun deepNestingIsLeftToTheLenientReader() {
        val deep = "[".repeat(300) + "]".repeat(300)
        assertNull(JsonReader(deep).read())
        both(deep)
        both("[".repeat(150) + "1" + "]".repeat(150))
    }

    @Test
    fun madeUpDocumentsReadTheSame() {
        val r = Random(411)
        val words = listOf("id", "title", "updatedAt", "中文", "a \"quoted\" one", "back\\slash", "line\nbreak", "tab\t", "", "😀", "\u0001", "it’s", "/path/x")
        fun make(d: Int): JsonValue = when (r.nextInt(if (d > 4) 5 else 8)) {
            0 -> JsonValue.Null
            1 -> JsonValue.Bool(r.nextBoolean())
            2 -> JsonValue.Num(r.nextInt(-5000, 5000).toDouble())
            3 -> JsonValue.Num(r.nextDouble(-1e6, 1e6))
            4 -> JsonValue.Str(words.random(r) + words.random(r))
            5 -> JsonValue.Arr(List(r.nextInt(6)) { make(d + 1) })
            else -> JsonValue.Obj((0 until r.nextInt(if (r.nextInt(8) == 0) 40 else 9)).associate { words.random(r) + (it % 12) to make(d + 1) })
        }
        repeat(600) {
            val v = make(0)
            for (t in listOf(v.text, v.prettyText)) {
                assertNotNull(t, JsonReader(t).read())
                both(t)
            }
            assertEquals(v, JsonValue.parse(v.text))
            assertEquals(v.toElement().toString(), v.text)
            // Cut or changed anywhere, both still agree.
            val t = v.text
            both(t.substring(0, r.nextInt(t.length + 1)))
            val at = r.nextInt(t.length)
            both(t.replaceRange(at, at + 1, "\"\\{}[],:01e.-tn x".random(r).toString()))
        }
    }

    @Test
    fun whatIsWrittenIsWhatTheLibraryWrites() {
        val odd = (0..0x2ff).map { it.toChar() }.joinToString("") + "\u2028\u2029\ufeff\uffff 中文 😀 \ud83d x \ude00"
        val v = JsonValue.Obj(linkedMapOf(
            odd to JsonValue.Str(odd), "" to JsonValue.Str(""), "e" to JsonValue.Arr(emptyList()), "o" to JsonValue.Obj(emptyMap()), "n" to JsonValue.Null,
            "d" to JsonValue.Arr(listOf(0.0, -0.0, 1.0, -7.0, 0.1, 1e14, 999999999999999.0, 1e15, 1.5e15, 1e300, -1e-7, 1766000000000.0, 1.0 / 3, Double.MIN_VALUE, Double.MAX_VALUE).map { JsonValue.Num(it) }),
        ))
        assertEquals(v.toElement().toString(), v.text)
        assertEquals(v.toElement().toString().toByteArray().toList(), v.encoded().toList())
        assertEquals("\"\"", JsonValue.Str("").text)
        assertEquals("NaN", JsonValue.Num(Double.NaN).text)
    }

    @Test
    fun aSmallObjectIsAnOrdinaryMap() {
        val m = JsonValue.parse("""{"b":1,"a":2,"c":null}""")!!.obj!!
        val plain = linkedMapOf<String, JsonValue>("b" to JsonValue.Num(1.0), "a" to JsonValue.Num(2.0), "c" to JsonValue.Null)
        assertEquals(plain, m)
        assertEquals(m, plain)
        assertEquals(plain.hashCode(), m.hashCode())
        assertEquals(listOf("b", "a", "c"), m.keys.toList())
        assertEquals(plain.values.toList(), m.values.toList())
        assertEquals(plain.toString(), m.toString())
        assertTrue("a" in m)
        assertTrue("d" !in m)
        assertNull(m["d"])
        assertEquals(plain - "b", m - "b")
        assertEquals(plain + ("d" to JsonValue.Null), m + ("d" to JsonValue.Null))
        val it = m.entries.iterator()
        repeat(3) { _ -> it.next() }
        assertTrue(runCatching { it.next() }.exceptionOrNull() is NoSuchElementException)
    }

    @Test
    fun aLongAnswerIsReadOffTheCallersThread() = runBlocking {
        val here = Thread.currentThread()
        suspend fun readOn(size: Int): Thread {
            val r = HttpResponse(200, emptyMap(), "\"${"x".repeat(size)}\"".toByteArray())
            assertSame(r.json, r.json)
            return r.read { Thread.currentThread() }
        }
        assertSame(here, readOn(100))
        assertTrue(readOn(HttpResponse.READ_HERE_MAX) !== here)
    }
}
