package me.yetone.alma.support

import androidx.compose.runtime.MutableFloatState
import androidx.compose.runtime.MutableIntState
import androidx.compose.runtime.MutableLongState
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.runtime.snapshots.SnapshotStateList
import androidx.compose.runtime.snapshots.SnapshotStateMap

/**
 * State an `object` holds. An object is built by whoever touches it first,
 * which may be a background thread reading a reply ahead (MarkdownAhead)
 * while the screen is in the middle of a composition. A plain mutableStateOf
 * made there is newer than that composition, and reading it from there throws
 * "Reading a state that was created after the snapshot was taken" — a crash
 * (postmortem/452). Made inside a snapshot of its own, a state also carries a
 * first value every earlier composition may read.
 */
fun <T> sharedStateOf(value: T): MutableState<T> = readableEverywhere { mutableStateOf(value) }

fun sharedIntStateOf(value: Int): MutableIntState = readableEverywhere { mutableIntStateOf(value) }

fun sharedLongStateOf(value: Long): MutableLongState = readableEverywhere { mutableLongStateOf(value) }

fun sharedFloatStateOf(value: Float): MutableFloatState = readableEverywhere { mutableFloatStateOf(value) }

fun <T> sharedStateListOf(): SnapshotStateList<T> = readableEverywhere { mutableStateListOf() }

fun <K, V> sharedStateMapOf(): SnapshotStateMap<K, V> = readableEverywhere { mutableStateMapOf() }

/**
 * Runs [make] so that any state first made in it, by Alma or by Compose
 * itself, can be read by a composition that began earlier on another thread.
 * For work off the main thread that touches Compose (measuring text ahead).
 */
fun <T> readableEverywhere(make: () -> T): T {
    // Inside a composition (or any snapshot) Compose gives the state that
    // first value itself.
    if (Snapshot.isInSnapshot) return make()
    val own = Snapshot.takeMutableSnapshot()
    try {
        val state = own.enter { make() }
        own.apply().check()
        return state
    } finally {
        own.dispose()
    }
}
