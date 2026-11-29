package me.yetone.alma.markdown

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The same cases as the desktop's codeurl_test.go and iOS's
 *  CodeURLTests.swift: the three must agree on what code opens. */
class CodeUrlTest {
    @Test fun wholeCodeOnly() {
        val cases = mapOf(
            "http://10.0.0.111:8788/" to "http://10.0.0.111:8788/",
            "http://my.local:8788/" to "http://my.local:8788/",
            "https://example.com/a?b=1#c" to "https://example.com/a?b=1#c",
            " http://localhost:3000 " to "http://localhost:3000",
            "my.local:8788" to "http://my.local:8788",
            "my.local:8788/api?x=1" to "http://my.local:8788/api?x=1",
            "localhost:3000" to "http://localhost:3000",
            "LOCALHOST:3000" to "http://LOCALHOST:3000",
            "127.0.0.1:5173" to "http://127.0.0.1:5173",
            "10.0.0.111:8788" to "http://10.0.0.111:8788",
            "10.36.64.187:9090" to "http://10.36.64.187:9090",
            "[::1]:8080" to "http://[::1]:8080",
            "nas.home.arpa:5000" to "http://nas.home.arpa:5000",
            "router.lan:80" to "http://router.lan:80",
            "api.internal:8443/health" to "http://api.internal:8443/health",
            "app.localhost:3000" to "http://app.localhost:3000",
            "curl http://x" to null,
            "~/path/to/file" to null,
            "app.py:3" to null,
            "main.rs:12:4" to null,
            "src/app.ts:10" to null,
            "example.com:8080" to null,
            "0.0.0.0:8788" to null,
            "*:8788" to null,
            "localhost" to null,
            "localhost:0" to null,
            "localhost:70000" to null,
            "999.1.1.1:80" to null,
            "my.local" to null,
            "my.local:8788 and more" to null,
            "http://" to null,
            "ftp://my.local/" to null,
            "PID 71516" to null,
            "http://my.local:8788/\nnext" to null,
        )
        for ((code, want) in cases) assertEquals(code, want, CodeUrl.url(code))
    }

    @Test fun outputWords() {
        val text = "Serving on http://localhost:3000/ (LAN: my.local:8788, 10.0.0.111:8788).\nbind 0.0.0.0:8788 *:8788 app.py:3 \"http://x.test/a\""
        val got = CodeUrl.words(text).map { "${text.substring(it.start, it.end)} → ${it.url}" }
        assertEquals(
            listOf(
                "http://localhost:3000/ → http://localhost:3000/",
                "my.local:8788 → http://my.local:8788",
                "10.0.0.111:8788 → http://10.0.0.111:8788",
                "http://x.test/a → http://x.test/a",
            ),
            got,
        )
        assertTrue(CodeUrl.words("no addresses here").isEmpty())
    }

    @Test fun loopback() {
        assertTrue(CodeUrl.isLoopback("http://localhost:3000"))
        assertTrue(CodeUrl.isLoopback("http://127.0.0.1:5173/"))
        assertTrue(CodeUrl.isLoopback("http://[::1]:8080"))
        assertFalse(CodeUrl.isLoopback("http://my.local:8788"))
        assertFalse(CodeUrl.isLoopback("http://10.0.0.111:8788/"))
    }
}
