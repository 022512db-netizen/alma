package me.yetone.alma.app

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test

/** X (@khoilv): the threads Alma opens to look at a stopped herdr chat stay out of the list. */
class HerdrFollowUpTest {
    private fun hidden(json: String) = isHerdrFollowUp(JsonValue.parse(json)!!)

    @Test fun flaggedAndLegacyFollowUpsAreHidden() {
        assertEquals(true, hidden("""{"title":"herdr · alma","metadata":{"personalRun":{"kind":"dispatch","herdrFollowUp":true}}}"""))
        assertEquals(true, hidden("""{"title":"herdr · alma","metadata":{"personalRun":{"kind":"dispatch"}}}"""))
        assertEquals(true, hidden("""{"title":"herdr","metadata":{"personalRun":{"kind":"dispatch"}}}"""))
    }

    @Test fun otherThreadsStay() {
        assertEquals(false, hidden("""{"title":"Fix the build","metadata":{"personalRun":{"kind":"dispatch"}}}"""))
        assertEquals(false, hidden("""{"title":"herdr · notes"}"""))
        assertEquals(false, hidden("""{"title":"herdr · notes","metadata":{}}"""))
    }
}
