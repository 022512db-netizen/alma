package me.yetone.alma.artifacts

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** A zip is fetched as bytes, never through the text endpoint (Discord: jym). */
class BinaryFileTest {
    @Test fun archivesAreBinary() {
        assertTrue(FileKind.isBinary("output.zip"))
        assertTrue(FileKind.isBinary("out/build.TAR.GZ"))
        assertTrue(FileKind.isBinary("app.apk"))
        assertFalse(FileKind.isBinary("notes.md"))
        assertFalse(FileKind.isBinary("report.pdf"))
        assertFalse(FileKind.isBinary("Makefile"))
    }

    @Test fun aNulMarksBytesUnderAnUnknownName() {
        assertTrue(FileKind.looksBinary("PK\u0003\u0004\u0014\u0000\u0000"))
        assertFalse(FileKind.looksBinary("中文 text\n\twith tabs"))
        assertFalse(FileKind.looksBinary(""))
    }
}
