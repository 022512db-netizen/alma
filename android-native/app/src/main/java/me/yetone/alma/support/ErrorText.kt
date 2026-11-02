// What iOS shows for a failed request: URLError's localizedDescription
// (en_US) for the network failures both platforms meet, so an error state
// reads the same. Anything else keeps its own message.

package me.yetone.alma.support

import java.io.EOFException
import java.io.InterruptedIOException
import java.net.ConnectException
import java.net.NoRouteToHostException
import java.net.SocketException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import javax.net.ssl.SSLException

object ErrorText {
    fun of(e: Throwable, fallback: String): String {
        val cause = generateSequence(e) { it.cause }.take(5)
        for (c in cause) when (c) {
            is SocketTimeoutException -> return "The request timed out."
            is UnknownHostException -> return "A server with the specified hostname could not be found."
            is ConnectException, is NoRouteToHostException -> return "Could not connect to the server."
            is SSLException -> return "An SSL error has occurred and a secure connection to the server cannot be made."
            is EOFException -> return "The network connection was lost."
            is SocketException -> return "The network connection was lost."
            is InterruptedIOException -> if (c.message?.contains("timeout", true) == true) return "The request timed out."
        }
        return e.message ?: fallback
    }
}
