package me.yetone.alma.design

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.objectweb.asm.ClassReader
import org.objectweb.asm.ClassVisitor
import org.objectweb.asm.MethodVisitor
import org.objectweb.asm.Opcodes
import java.io.File
import java.util.zip.ZipFile

/**
 * What `remember` hands back is cast to its type, null or not, so a type the
 * phone's Android lacks kills the page there even behind an SDK_INT check
 * inside the remember (postmortem/489). Such a type is kept in a class of ours.
 */
class RememberedTypesTest {
    private val minSdk = 28

    /** Composables that return before their remember on an Android without the type. */
    private val returnEarly = setOf("me/yetone/alma/design/TouchRippleKt")

    @Test fun noComposableRemembersATypeOlderAndroidsLack() {
        val newer = newerTypes()
        assertTrue("RuntimeShader is known to be newer", "android/graphics/RuntimeShader" in newer)
        val found = sortedSetOf<String>()
        var seen = 0
        for (at in System.getProperty("java.class.path").split(File.pathSeparator).map(::File)) when {
            at.isDirectory -> for (f in File(at, "me/yetone/alma").walk().filter { it.extension == "class" }) {
                seen++
                scan(f.readBytes(), newer, found)
            }
            // The app's own classes come as one jar in the build folder.
            at.extension == "jar" && "${File.separator}build${File.separator}" in at.path -> ZipFile(at).use { zip ->
                for (e in zip.entries()) if (e.name.startsWith("me/yetone/alma/") && e.name.endsWith(".class")) {
                    seen++
                    scan(zip.getInputStream(e).use { it.readBytes() }, newer, found)
                }
            }
        }
        assertTrue("the app's classes were read ($seen)", seen > 1000)
        assertEquals("remembered types newer than Android API $minSdk", emptySet<String>(), found.toSet())
    }

    @Test fun theScanSeesTheCastThatCrashed() {
        // TouchRipple still remembers one, after its early return: the scan has to see it there.
        val bytes = javaClass.classLoader!!.getResourceAsStream("me/yetone/alma/design/TouchRippleKt.class")!!.readBytes()
        val found = sortedSetOf<String>()
        scan(bytes, newerTypes(), found, except = emptySet())
        assertTrue("$found", found.any { "RuntimeShader" in it })
    }

    private fun scan(bytes: ByteArray, newer: Set<String>, found: MutableSet<String>, except: Set<String> = returnEarly) {
        ClassReader(bytes).accept(object : ClassVisitor(Opcodes.ASM9) {
            var owner = ""
            override fun visit(v: Int, access: Int, name: String, sig: String?, sup: String?, ifs: Array<out String>?) { owner = name }
            override fun visitMethod(access: Int, name: String, desc: String, sig: String?, ex: Array<out String>?): MethodVisitor? {
                if (owner.substringBefore('$') in except) return null
                var remembers = false
                val casts = ArrayList<String>()
                return object : MethodVisitor(Opcodes.ASM9) {
                    override fun visitMethodInsn(op: Int, o: String, n: String, d: String, itf: Boolean) {
                        if (o == "androidx/compose/runtime/Composer" && n == "rememberedValue") remembers = true
                    }
                    override fun visitTypeInsn(op: Int, type: String) {
                        if (op == Opcodes.CHECKCAST && type in newer) casts += type
                    }
                    override fun visitEnd() { if (remembers) casts.forEach { found += "$owner.$name: $it" } }
                }
            }
        }, ClassReader.SKIP_DEBUG or ClassReader.SKIP_FRAMES)
    }

    /** Every framework class that came after [minSdk], from the SDK's own list. */
    private fun newerTypes(): Set<String> {
        val sdk = File("../local.properties").takeIf { it.isFile }?.readLines()?.firstOrNull { it.startsWith("sdk.dir=") }?.substringAfter('=')
            ?: System.getenv("ANDROID_HOME") ?: System.getenv("ANDROID_SDK_ROOT")
        val list = File(sdk ?: "", "platforms").listFiles().orEmpty().map { File(it, "data/api-versions.xml") }
            .filter { it.isFile }.maxByOrNull { it.length() }
        assumeTrue("no Android SDK to read the API levels from", list != null)
        val row = Regex("""<class name="([^"]+)" since="([0-9]+)""")
        return list!!.useLines { ls -> ls.mapNotNull { row.find(it) }.filter { it.groupValues[2].toInt() > minSdk }.map { it.groupValues[1] }.toSet() }
    }
}
