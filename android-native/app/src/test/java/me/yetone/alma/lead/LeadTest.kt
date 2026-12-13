package me.yetone.alma.lead

import me.yetone.alma.networking.LeadAgentOption
import me.yetone.alma.networking.LeadComputer
import me.yetone.alma.networking.LeadHandoffTo
import me.yetone.alma.networking.LeadJson
import me.yetone.alma.networking.LeadLinks
import me.yetone.alma.networking.LeadLinksReply
import me.yetone.alma.networking.LeadOpen
import me.yetone.alma.networking.LeadTargets
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.After
import org.junit.Before
import org.junit.Test
import java.util.Locale

class LeadTest {
    private val was = Locale.getDefault()
    @Before fun english() = Locale.setDefault(Locale.US)
    @After fun restore() = Locale.setDefault(was)

    private fun links(json: String): LeadLinks = (LeadJson.links(JsonValue.parse(json)) as LeadLinksReply.Full).links

    private val now = 1_765_000_000_000L

    private val fixture = """
    {"etag":"e7","ref":"alma:t1",
     "lead":{"ref":"alma:t1","title":"Ship v2","goal":"Ship the v2 site","active":true,"createdAt":1765000000000,"open":{"threadId":"t1"}},
     "children":[
       {"ref":"herdr:a1b2c3d4e5f60718/p9","n":2,"agent":"claude","kind":"herdr","computer":{"id":"a1b2c3d4e5f60718","label":"Mac mini"},
        "title":"API","origin":"spawn","state":"needs_you","lastReply":"Which port?","updatedAt":${now - 180_000},"archived":false,
        "open":{"pane":"p9","computer":{"id":"a1b2c3d4e5f60718","label":"Mac mini"}}},
       {"ref":"alma:t2","n":1,"agent":"alma","kind":"alma","computer":null,"title":"Copy","origin":"spawn","state":"working",
        "lastReply":null,"updatedAt":${now - 30_000},"archived":false,"open":{"threadId":"t2"}},
       {"ref":"herdr:p3","n":3,"agent":"codex","kind":"herdr","computer":null,"title":"Old","origin":"attach","state":"done",
        "lastReply":"done","updatedAt":${now - 7_200_000},"archived":true,"open":{"pane":"p3"}},
       {"ref":"herdr:p4","n":4,"agent":"pi","kind":"herdr","computer":null,"title":"Tests","origin":"spawn","state":"done",
        "updatedAt":${now - 90_000_000},"archived":false,"open":{"pane":"p4"}}
     ],
     "ledBy":{"ref":"herdr:p1","title":"Parent","goal":"","active":true,"createdAt":0,"open":{"pane":"p1"}},
     "handoffFrom":{"ref":"alma:t0","agent":"alma","kind":"alma","computer":null,"title":"Earlier","at":1,"open":{"threadId":"t0"}},
     "handoffTo":[{"ref":"herdr:a1b2c3d4e5f60718/p7","agent":"claude","kind":"herdr","computer":{"id":"a1b2c3d4e5f60718","label":"Mac mini"},
        "title":"Next","at":2,"open":{"pane":"p7","computer":{"id":"a1b2c3d4e5f60718","label":"Mac mini"}}}]
    }
    """

    @Test fun decodesLinks() {
        val l = links(fixture)
        assertEquals("e7", l.etag)
        assertEquals("Ship the v2 site", l.lead?.goal)
        assertTrue(l.lead?.active == true)
        // Ordered by n.
        assertEquals(listOf(1, 2, 3, 4), l.children.map { it.n })
        val api = l.children[1]
        assertEquals("needs_you", api.state)
        assertEquals("Mac mini", api.computer?.label)
        assertEquals(LeadOpen(pane = "p9", computer = LeadComputer("a1b2c3d4e5f60718", "Mac mini")), api.open)
        assertNull(l.children[0].computer)
        assertNull(l.children[0].lastReply)
        assertEquals(3, l.shown.size)
        assertEquals(listOf("Old"), l.archived.map { it.title })
        assertEquals("p1", l.ledBy?.open?.pane)
        assertEquals("t0", l.handoffFrom?.open?.threadId)
        assertEquals(1, l.handoffTo.size)
        assertFalse(l.isEmpty)
    }

    @Test fun decodesOtherReplies() {
        assertEquals(LeadLinksReply.Unchanged, LeadJson.links(JsonValue.parse("""{"unchanged":true}""")))
        assertNull(LeadJson.links(JsonValue.parse("[1]")))
        val empty = links("""{"etag":"e","ref":"herdr:p1","lead":null,"children":[],"ledBy":null,"handoffFrom":null,"handoffTo":[]}""")
        assertTrue(empty.isEmpty)
        assertFalse(Lead.showsStrip(empty))
        // Lead mode on before the first thread: the strip shows it took.
        val modeOnly = links("""{"etag":"e","ref":"herdr:p1","lead":{"ref":"herdr:p1","title":"","goal":"","active":true,"createdAt":1,"open":{}},"children":[],"ledBy":null,"handoffFrom":null,"handoffTo":[]}""")
        assertTrue(Lead.showsStrip(modeOnly))
        // A child without the optional fields still reads.
        val c = LeadJson.child(JsonValue.parse("""{"ref":"alma:x"}"""))!!
        assertEquals("alma", c.agent)
        assertEquals("alma", c.kind)
        assertEquals("idle", c.state)
        assertFalse(c.archived)
    }

    @Test fun decodesAllAndTargets() {
        val all = LeadJson.all(JsonValue.parse("""{"leads":[{"ref":"alma:t1","title":"Ship","goal":"g","active":true,"open":{"threadId":"t1"},
            "counts":{"total":4,"working":1,"needs_you":2,"done":1}}]}"""))
        assertEquals(1, all.size)
        assertEquals(2, all[0].needsYou)
        assertEquals(4, all[0].total)
        val t = LeadJson.targets(JsonValue.parse("""{"agents":[{"id":"codex","label":"Codex","installed":true},{"id":"alma","label":"Alma","installed":true},
            {"id":"agy","label":"agy","installed":false}],"computers":[{"id":"aaaa","label":"MacBook","state":"online"},{"id":"bbbb","label":"Mac mini","state":"online"}],
            "cwd":"/src/app","projectId":null,"defaultAgent":"claude"}"""))
        assertEquals(listOf("alma", "codex"), HandOff.installed(t).map { it.id })
        // The default isn't installed: the first installed one.
        assertEquals("alma", HandOff.defaultAgent(t))
        assertEquals("/src/app", t.cwd)
        assertNull(t.projectId)
        assertEquals(2, t.computers.size)
    }

    @Test fun handoffRequest() {
        val t = LeadTargets(listOf(LeadAgentOption("claude", "Claude Code", true)), emptyList(), "/src", "proj1", "claude")
        assertEquals(LeadHandoffTo("claude", "bbbb", cwd = "/x"), HandOff.to(t, "claude", "bbbb", " /x "))
        assertEquals(LeadHandoffTo("claude", null, cwd = null), HandOff.to(t, "claude", null, ""))
        assertEquals(LeadHandoffTo("alma", null, projectId = "proj1"), HandOff.to(t, "alma", "bbbb", "/src")) // an Alma chat runs on its own computer (Discord: jym)
        val body = LeadJson.handoffBody("herdr:p1", LeadHandoffTo("codex", cwd = "/src"), "  keep going ")
        assertEquals("herdr:p1", body["from"]?.string)
        assertEquals("codex", body["to"]?.get("agent")?.string)
        assertEquals("/src", body["to"]?.get("cwd")?.string)
        assertNull(body["to"]?.get("computer"))
        assertEquals("keep going", body["note"]?.string)
        assertNull(LeadJson.handoffBody("alma:t", LeadHandoffTo("alma"), " ")["note"])
    }

    @Test fun states() {
        assertEquals(LeadTone.NeedsYou, Lead.tone("needs_you"))
        assertEquals(LeadTone.Working, Lead.tone("working"))
        assertEquals(LeadTone.Starting, Lead.tone("starting"))
        assertEquals(LeadTone.Done, Lead.tone("done"))
        assertEquals(LeadTone.Quiet, Lead.tone("idle"))
        assertEquals(LeadTone.Quiet, Lead.tone("error"))
        assertEquals(LeadTone.Gone, Lead.tone("stopped"))
        assertEquals(LeadTone.Gone, Lead.tone("missing"))
        assertEquals("Needs you", LeadL.state("needs_you"))
        assertEquals("Gone", LeadL.state("missing"))
    }

    /** An Alma from before Lead answers 404 "Route not found": the switch
     *  says the computer's Alma needs updating instead of failing silently. */
    @Test fun oldServerSaysUpdate() {
        val m = LeadLinksModel("herdr:p1")
        kotlinx.coroutines.runBlocking { m.call { throw me.yetone.alma.networking.ApiError(404, "Route not found") } }
        assertEquals(LeadL.unsupported, m.error)
        kotlinx.coroutines.runBlocking { m.call { throw me.yetone.alma.networking.ApiError(409, "The chat is mid-turn") } }
        assertEquals("The chat is mid-turn", m.error)
    }

    @Test fun countsAndMeta() {
        val l = links(fixture)
        assertTrue(Lead.showsStrip(l))
        // The archived thread isn't counted.
        assertEquals("3 threads · 1 needs you", Lead.counts(l.children))
        assertEquals("1 thread", Lead.counts(l.children.filter { it.n == 1 }))
        assertEquals("Claude Code · Mac mini · Needs you · 3m", Lead.meta(l.children[1], now))
        assertEquals("Alma · Working · now", Lead.meta(l.children[0], now))
        assertEquals("pi · Done · 1d", Lead.meta(l.children[3], now))
        assertEquals("2h", Lead.ago(now - 7_200_000, now))
    }

    @Test fun banners() {
        val b = Lead.banners(links(fixture))
        assertEquals(
            listOf("Led by Parent", "Continued from Earlier", "Continued in Next · Claude Code on Mac mini"),
            b.map { it.text },
        )
        assertEquals("p1", b[0].open.pane)
        val local = Lead.banners(links("""{"etag":"e","ref":"alma:t","handoffTo":[{"ref":"alma:t9","agent":"alma","title":"","open":{"threadId":"t9"}}]}"""))
        assertEquals(listOf("Continued in Untitled · Alma"), local.map { it.text })
        assertTrue(Lead.banners(null).isEmpty())
    }

    @Test fun openTargets() {
        val known = setOf("a1b2c3d4e5f60718", "ffff000011112222")
        // This computer's chat, from the one on screen.
        assertEquals(LeadTarget("t2", null), Lead.target(LeadOpen(threadId = "t2"), null, known))
        // A herdr chat on a paired computer: its pushKey.
        assertEquals(
            LeadTarget("herdr:p9", "a1b2c3d4e5f60718"),
            Lead.target(LeadOpen(pane = "p9", computer = LeadComputer("a1b2c3d4e5f60718", "Mac mini")), null, known),
        )
        // Null computer from a chat served by another computer: that one.
        assertEquals(LeadTarget("herdr:p1", "ffff000011112222"), Lead.target(LeadOpen(pane = "p1"), "ffff000011112222", known))
        // A computer this phone isn't paired with, or nothing to open.
        assertNull(Lead.target(LeadOpen(pane = "p1", computer = LeadComputer("0000000000000000", "Elsewhere")), null, known))
        assertNull(Lead.target(LeadOpen(), null, known))
    }
}
