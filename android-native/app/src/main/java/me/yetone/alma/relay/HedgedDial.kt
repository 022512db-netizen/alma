// A dial that always comes back, and doesn't bet the whole connect on one
// TCP flow. Port of Relay/HedgedDial.swift.
//
// On cellular (worse through a proxy app) one first flow that stalls (a lost
// SYN, a dead upstream connection the proxy picked) held the first connect
// for the whole 20 s handshake timeout even though a second try would have
// gone through in a second or two. And an attempt that ignores being
// cancelled (a socket stuck inside a connect) must not hold the dial past
// its deadline either.
//
// `HedgedDial.run` starts an attempt, starts another one if nothing has
// finished after `staggerMs`, hands back the first success (the losers are
// cancelled and any late success is discarded), and settles at `deadlineMs`
// whether or not the attempts ever return.

package me.yetone.alma.relay

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

object HedgedDial {
    /** No attempt finished before the deadline. */
    class Timeout : Exception("No attempt finished in time")

    /**
     * The first of up to [attempts] staggered runs of [operation] to succeed.
     * When every attempt started so far has failed, the last failure is
     * thrown at once (no waiting for the next stagger): a refused upgrade is
     * the caller's to retry. Throws [Timeout] at [deadlineMs], and the
     * caller's cancellation when it is cancelled, in both cases without
     * waiting for the attempts to wind down.
     */
    suspend fun <T : Any> run(
        attempts: Int = 1,
        staggerMs: Long,
        deadlineMs: Long,
        discard: (T) -> Unit = {},
        onLaunch: (Int) -> Unit = {},
        dispatcher: CoroutineDispatcher = Dispatchers.IO,
        operation: suspend (Int) -> T,
    ): T {
        // Not a child of the caller: an attempt that never returns must not
        // hold the caller's scope open after the race is decided.
        val race = CoroutineScope(SupervisorJob() + dispatcher)
        val result = CompletableDeferred<T>()
        val lock = Any()
        var running = 0

        fun launch(n: Int) {
            synchronized(lock) {
                if (result.isCompleted) return
                running += 1
            }
            race.launch {
                val outcome = runCatching { operation(n) }
                outcome.onSuccess { v -> if (!result.complete(v)) discard(v) }
                outcome.onFailure { e ->
                    val last = synchronized(lock) { running -= 1; running == 0 }
                    if (last) result.completeExceptionally(e)
                }
            }
            onLaunch(n)
        }

        try {
            launch(0)
            race.launch {
                for (n in 1 until maxOf(attempts, 1)) {
                    delay(staggerMs)
                    if (result.isCompleted) return@launch
                    launch(n)
                }
            }
            return withTimeoutOrNull(deadlineMs) { result.await() } ?: throw Timeout()
        } finally {
            // Settle first so a late success counts as a loser and is discarded.
            result.completeExceptionally(Timeout())
            race.cancel()
        }
    }
}
