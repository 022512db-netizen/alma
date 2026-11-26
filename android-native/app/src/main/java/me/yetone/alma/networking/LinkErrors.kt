package me.yetone.alma.networking

import me.yetone.alma.relay.RelayError
import java.io.EOFException
import java.net.ConnectException
import java.net.SocketException
import java.net.SocketTimeoutException
import kotlin.coroutines.cancellation.CancellationException

/**
 * The link to the computer dropped under the request: the tunnel closed or
 * is redialling, or the network went. The connection banner says so and
 * the load runs again once the link is back; the screen must not turn into
 * "couldn't load" over it (port of LinkErrors.swift `isLinkDrop`).
 */
val Throwable.isLinkDrop: Boolean
    get() = generateSequence(this) { it.cause }.take(5).any {
        it is CancellationException || it is DeliveryUnknown ||
            it is RelayError.Closed || it is RelayError.Unsent || it is RelayError.NotConnected || it is RelayError.Timeout ||
            it is SocketException || it is SocketTimeoutException || it is EOFException || it is ConnectException
    }
