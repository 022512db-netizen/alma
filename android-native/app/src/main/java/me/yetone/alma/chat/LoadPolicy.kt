package me.yetone.alma.chat

/**
 * What a call for a chat's load does with the load already on its way.
 *
 * Cancelling a fetch over the relay throws away every byte of the page read
 * so far, and the next one starts from nothing. After a reconnect the link
 * coming back (`sync_connected`), the app resuming and the page re-attaching
 * each asked for a load within seconds of one another, and each used to
 * cancel the one before: a first load that needed 30 s on a slow cellular
 * VPN was restarted after 7 s, then after 10 s, and the page spun on.
 *
 * A fetch in flight across a dropped tunnel is not kept alive by this: the
 * teardown fails every request on the old tunnel, so the one still running
 * after a reconnect was sent on the new one (or is waiting to retry there).
 */
object LoadPolicy {
    enum class Action {
        /** Nothing on its way: fetch now. */
        Start,
        /** Let the one on its way finish; it answers for this call too. */
        Keep,
        /** Let it finish, then fetch once more (a loaded chat catching up). */
        FollowUp,
    }

    /** A page, the link or the app came back with the chat not loaded yet. */
    fun onAsk(jobActive: Boolean): Action = if (jobActive) Action.Keep else Action.Start

    /** The thread socket reconnected (`sync_connected`). A loaded chat's
     *  refetch in flight may predate what the socket missed, so one more
     *  follows it. A first load in flight was sent on the link that is up
     *  now and is the whole page the chat waits on: fetching the same
     *  page again right after it only doubles the wait on a slow link. */
    fun onResync(loaded: Boolean, jobActive: Boolean): Action = when {
        !jobActive -> Action.Start
        loaded -> Action.FollowUp
        else -> Action.Keep
    }
}
