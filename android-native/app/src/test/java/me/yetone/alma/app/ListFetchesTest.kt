package me.yetone.alma.app

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * Discord (pseudoyu): GET /api/threads 150-600 times a minute through the
 * relay. Thread-list fetches are coalesced: one at a time, and the triggers
 * that arrive while one runs share a single trailing run.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class ListFetchesTest {
    @Test fun triggersDuringAFetchShareOneTrailingRun() = runTest {
        val f = ListFetches<ListFetch>(backgroundScope)
        val ran = mutableListOf<ListFetch>()
        val gate = CompletableDeferred<Unit>()
        val op: suspend (ListFetch) -> Unit = { k -> ran += k; if (ran.size == 1) gate.await() }
        val first = launch { f.run(ListFetch.Bootstrap, op) }
        advanceUntilIdle()
        // A reconnect and a few more while the bootstrap is still out.
        val others = List(5) { launch { f.run(ListFetch.Refresh, op) } }
        advanceUntilIdle()
        gate.complete(Unit)
        first.join(); others.forEach { it.join() }
        assertEquals("six triggers, two fetches", listOf(ListFetch.Bootstrap, ListFetch.Refresh), ran)
        assertEquals(2, f.runs)
    }

    @Test fun theTrailingRunIsTheLargestKindAskedFor() = runTest {
        val f = ListFetches<ListFetch>(backgroundScope)
        val ran = mutableListOf<ListFetch>()
        val gate = CompletableDeferred<Unit>()
        val op: suspend (ListFetch) -> Unit = { k -> ran += k; if (ran.size == 1) gate.await() }
        val first = launch { f.run(ListFetch.Refresh, op) }
        advanceUntilIdle()
        val a = launch { f.run(ListFetch.Refresh, op) }
        val b = launch { f.run(ListFetch.Bootstrap, op) }
        advanceUntilIdle()
        gate.complete(Unit)
        first.join(); a.join(); b.join()
        assertEquals(listOf(ListFetch.Refresh, ListFetch.Bootstrap), ran)
    }

    @Test fun sequentialTriggersEachFetch() = runTest {
        val f = ListFetches<ListFetch>(backgroundScope)
        var n = 0
        f.run(ListFetch.Refresh) { n += 1 }
        f.run(ListFetch.Refresh) { n += 1 }
        assertEquals("nothing is skipped once a fetch is done", 2, n)
    }
}
